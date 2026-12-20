package luau

/*
#include "bridge.h"
*/
import "C"

// Selects standard libraries for NewStateWith.
type Lib uint32

const (
	LibBase      Lib = C.BRIDGE_LIB_BASE
	LibCoroutine Lib = C.BRIDGE_LIB_COROUTINE
	LibTable     Lib = C.BRIDGE_LIB_TABLE
	LibOS        Lib = C.BRIDGE_LIB_OS
	LibString    Lib = C.BRIDGE_LIB_STRING
	LibBit32     Lib = C.BRIDGE_LIB_BIT32
	LibBuffer    Lib = C.BRIDGE_LIB_BUFFER
	LibUTF8      Lib = C.BRIDGE_LIB_UTF8
	LibClass     Lib = C.BRIDGE_LIB_CLASS
	LibMath      Lib = C.BRIDGE_LIB_MATH
	LibDebug     Lib = C.BRIDGE_LIB_DEBUG
	LibVector    Lib = C.BRIDGE_LIB_VECTOR

	// LibNone opens no libraries at all, not even the base library.
	LibNone Lib = C.BRIDGE_LIB_NONE

	// LibDefault is the set a zero-value Options opens.
	LibDefault = LibBase | LibCoroutine | LibTable | LibOS | LibString | LibBit32 |
		LibBuffer | LibUTF8 | LibMath | LibDebug | LibVector

	// LibAll opens every library this binding knows about.
	LibAll = LibDefault | LibClass
)

// Options configures a new Luau State.
type Options struct {
	// Picks the standard libraries scripts get. The zero value opens Luau's
	// default set. Use LibNone for no libraries.
	Libs Lib

	// Caps the memory the state may allocate, in bytes. 0 means no limit.
	MemoryLimit int

	// Enables Luau native code generation when the host CPU and build support it.
	// Unsupported hosts transparently keep using the bytecode interpreter.
	NativeCodeGen bool

	// Also compiles cold functions instead of only functions Luau considers
	// profitable for native compilation. This can increase startup time and code size.
	NativeCodeGenColdFunctions bool

	// Restricts compilation to chunks marked with --!native or functions marked
	// with @native. When false, Luau's default profitability heuristics apply.
	NativeCodeGenOnlyNativeModules bool
}
