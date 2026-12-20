//go:build amd64 && (linux || darwin || freebsd || netbsd)

package amd64

import (
	"fmt"
	"runtime"
	"unsafe"

	"github.com/go-webgpu/goffi/internal/arch"
	"github.com/go-webgpu/goffi/internal/syscall"
	"github.com/go-webgpu/goffi/types"
)

type preparedArgument struct {
	typ       *types.TypeDescriptor
	scalar    bool
	reg       int
	sse       bool
	stackWord int
	structure sysvPlacement
}

type preparedFunction struct {
	implementation *Implementation
	cif            *types.CallInterface
	arguments      []preparedArgument
	stackWords     int
	sret           bool
}

// PrepareFunction computes the System V register and stack placement once.
// Per-call execution only copies argument values into those precomputed slots.
func (i *Implementation) PrepareFunction(cif *types.CallInterface) (arch.PreparedFunctionExecutor, error) {
	if cif == nil || cif.ReturnType == nil {
		return nil, fmt.Errorf("goffi: prepared call requires a prepared CallInterface")
	}
	if len(cif.ArgTypes) != cif.ArgCount {
		return nil, fmt.Errorf("goffi: CallInterface has %d argument types for %d arguments", len(cif.ArgTypes), cif.ArgCount)
	}

	allocator := SysVAllocator{}
	sret := sysvRetInMemory(cif)
	if sret {
		allocator.GPR()
	}

	arguments := make([]preparedArgument, len(cif.ArgTypes))
	for index, argType := range cif.ArgTypes {
		if argType == nil {
			return nil, fmt.Errorf("goffi: argument type %d is nil", index)
		}
		if argType.Size > MaxStackBytes {
			return nil, fmt.Errorf("goffi: a %d-byte argument exceeds the %d bytes of stack supported", argType.Size, MaxStackBytes)
		}

		argument := preparedArgument{typ: argType}
		if argType.Kind == types.StructType {
			argument.structure = allocator.place(argType)
		} else {
			argument.scalar = true
			argument.reg, argument.sse, argument.stackWord = allocator.placeScalar(argType)
		}
		arguments[index] = argument
	}

	stackBytes := allocator.StackBytes()
	if stackBytes > MaxStackBytes {
		return nil, fmt.Errorf("goffi: arguments need %d bytes of stack, the amd64 call path supports %d", stackBytes, MaxStackBytes)
	}

	cifCopy := *cif
	cifCopy.ArgTypes = append([]*types.TypeDescriptor(nil), cif.ArgTypes...)
	return &preparedFunction{
		implementation: i,
		cif:            &cifCopy,
		arguments:      arguments,
		stackWords:     int(stackBytes / 8),
		sret:           sret,
	}, nil
}

func (prepared *preparedFunction) Execute(
	fn unsafe.Pointer,
	rvalue unsafe.Pointer,
	avalue []unsafe.Pointer,
) error {
	if fn == nil {
		return fmt.Errorf("goffi: prepared native function pointer is nil")
	}
	if len(avalue) != len(prepared.arguments) {
		return fmt.Errorf("goffi: %d argument values for %d prepared arguments", len(avalue), len(prepared.arguments))
	}

	var (
		gpr   [sysvGPRs]uintptr
		sse   [sysvSSEs]float64
		small [smallStackWords]uintptr
		stack []uintptr
	)
	if prepared.stackWords > len(small) {
		stack = make([]uintptr, prepared.stackWords)
	} else {
		stack = small[:prepared.stackWords]
	}

	if prepared.sret {
		gpr[0] = uintptr(rvalue)
	}

	setSSE := func(register int, bits uintptr) {
		*(*uintptr)(unsafe.Pointer(&sse[register])) = bits
	}

	for index, argument := range prepared.arguments {
		value := avalue[index]
		if value == nil && argument.typ.Size != 0 {
			return fmt.Errorf("goffi: argument %d has a nil value pointer", index)
		}

		if argument.scalar {
			word := scalarWord(argument.typ, value)
			switch {
			case argument.reg < 0:
				stack[argument.stackWord] = word
			case argument.sse:
				setSSE(argument.reg, word)
			default:
				gpr[argument.reg] = word
			}
			continue
		}

		placement := argument.structure
		size := argument.typ.Size
		if placement.onStack {
			for offset := uintptr(0); offset < size; offset += 8 {
				stack[placement.word+int(offset/8)] = loadWord(unsafe.Add(value, offset), min(8, size-offset))
			}
			continue
		}
		for piece := range placement.n {
			offset := uintptr(piece) * 8
			word := loadWord(unsafe.Add(value, offset), min(8, size-offset))
			if placement.sse[piece] {
				setSSE(placement.reg[piece], word)
			} else {
				gpr[placement.reg[piece]] = word
			}
		}
	}

	ret, ret2, floatRet, floatRet2, _ := syscall.CallNFloatErrno(uintptr(fn), gpr, sse, stack, 0)
	runtime.KeepAlive(avalue)
	runtime.KeepAlive(rvalue)

	if prepared.sret {
		return nil
	}

	retValue := uint64(ret)
	if prepared.cif.ReturnType.Kind == types.FloatType || prepared.cif.ReturnType.Kind == types.DoubleType {
		retValue = *(*uint64)(unsafe.Pointer(&floatRet))
	}
	return prepared.implementation.handleReturn(
		prepared.cif,
		rvalue,
		retValue,
		uint64(ret2),
		floatRet,
		floatRet2,
	)
}
