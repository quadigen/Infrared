package libs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type clangASTNode struct {
	Kind               string          `json:"kind"`
	Name               string          `json:"name"`
	MangledName        string          `json:"mangledName"`
	Variadic           bool            `json:"variadic"`
	CompleteDefinition bool            `json:"completeDefinition"`
	TagUsed            string          `json:"tagUsed"`
	IsBitfield         bool            `json:"isBitfield"`
	Value              json.RawMessage `json:"value"`
	Type               struct {
		QualType          string `json:"qualType"`
		DesugaredQualType string `json:"desugaredQualType"`
	} `json:"type"`
	Inner []clangASTNode `json:"inner"`
}

type clangFunction struct {
	Name       string
	ReturnType string
	ParamTypes []string
	Variadic   bool
}

type clangField struct {
	Name     string
	Type     string
	Offset   uintptr
	BitField bool
}

type clangStruct struct {
	Name      string
	Tag       string
	Size      uintptr
	Alignment uintptr
	Fields    []clangField
}

type clangRecordLayout struct {
	Size         uintptr
	Alignment    uintptr
	FieldOffsets []uintptr
}

var (
	recordHeaderRE = regexp.MustCompile("^\\s*[0-9]+\\s+\\|\\s(struct|union)\\s+(.+?)\\s*$")
	recordFieldRE  = regexp.MustCompile("^\\s*([0-9]+)\\s+\\|\\s{3}(\\S.*)$")
	recordSizeRE   = regexp.MustCompile("^\\s*\\|\\s+\\[sizeof=([0-9]+),\\s*align=([0-9]+)\\]\\s*$")
)

func parseHeaderFunctions(options map[string]any) ([]clangFunction, map[string]string, map[string]*clangStruct, error) {
	functions, aliases, structs, _, err := parseHeaderWithEnums(options)
	return functions, aliases, structs, err
}

func parseHeaderWithEnums(options map[string]any) ([]clangFunction, map[string]string, map[string]*clangStruct, map[string]int64, error) {
	headers := stringList(options["headers"])
	generatedStructSource, _ := options["generatedStructSource"].(string)
	headerSource, _ := options["headerSource"].(string)
	if len(headers) == 0 && strings.TrimSpace(headerSource) == "" {
		return nil, nil, nil, nil, fmt.Errorf("native library loading requires options.headers or options.headerSource")
	}

	var source strings.Builder
	if strings.TrimSpace(generatedStructSource) != "" {
		source.WriteString(generatedStructSource)
		source.WriteByte('\n')
	}
	if strings.TrimSpace(headerSource) != "" {
		source.WriteString(headerSource)
		source.WriteByte('\n')
	}
	for _, header := range headers {
		header = strings.TrimSpace(header)
		if header == "" || strings.ContainsAny(header, "\r\n") {
			return nil, nil, nil, nil, fmt.Errorf("invalid header name %q", header)
		}
		fmt.Fprintf(&source, "#include %q\n", header)
	}

	clangPath := strings.TrimSpace(os.Getenv("INFRARED_CLANG"))
	if clangPath == "" {
		clangPath = "clang"
	}

	args := []string{"-x", "c", "-std=gnu11", "-fsyntax-only", "-Wno-everything", "-fno-color-diagnostics"}
	for _, dir := range stringList(options["includeDirs"]) {
		args = append(args, "-I", dir)
	}
	for _, define := range stringList(options["defines"]) {
		args = append(args, "-D"+define)
	}
	args = append(args, "-Xclang", "-ast-dump=json", "-")

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, clangPath, args...)
	cmd.Stdin = strings.NewReader(source.String())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	output, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, nil, nil, fmt.Errorf("clang header parsing timed out: %w", ctx.Err())
		}
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = err.Error()
		}
		return nil, nil, nil, nil, fmt.Errorf("clang could not parse the supplied headers: %s", detail)
	}

	var root clangASTNode
	if err := json.Unmarshal(output, &root); err != nil {
		return nil, nil, nil, nil, fmt.Errorf("could not decode Clang AST: %w", err)
	}

	enumConstants := make(map[string]int64)
	if err := collectEnumConstants(&root, enumConstants); err != nil {
		return nil, nil, nil, nil, err
	}

	aliases := make(map[string]string)
	collectTypedefs(&root, aliases)

	if runtime.GOOS == "linux" {
		for name, target := range map[string]string{
			"__size_t": "size_t", "__ssize_t": "long", "__off_t": "long",
			"__off64_t": "long", "__time_t": "long", "__clock_t": "long",
			"__pid_t": "int", "__uid_t": "unsigned int", "__gid_t": "unsigned int",
			"__mode_t": "unsigned int", "__dev_t": "unsigned long", "__ino_t": "unsigned long",
			"__nlink_t": "unsigned long", "__blksize_t": "long", "__blkcnt_t": "long",
			"__fsblkcnt_t": "unsigned long", "__fsfilcnt_t": "unsigned long",
		} {
			if _, exists := aliases[name]; !exists {
				aliases[name] = target
			}
		}
	}

	structs := make(map[string]*clangStruct)
	collectStructs(&root, structs, aliases)

	layouts, err := dumpRecordLayouts(source.String(), clangPath, options)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	for key, record := range structs {
		layout, exists := layouts[key]
		if !exists {
			delete(structs, key)
			continue
		}
		record.Size = layout.Size
		record.Alignment = layout.Alignment
		if len(record.Fields) != len(layout.FieldOffsets) {
			delete(structs, key)
			continue
		}
		for i := range record.Fields {
			record.Fields[i].Offset = layout.FieldOffsets[i]
		}
	}

	functions := make([]clangFunction, 0, 256)
	seen := make(map[string]bool)
	collectFunctions(&root, &functions, seen)

	return functions, aliases, structs, enumConstants, nil
}

func collectStructs(node *clangASTNode, structs map[string]*clangStruct, aliases map[string]string) {
	if node.Kind == "RecordDecl" && node.CompleteDefinition && node.Name != "" && node.TagUsed == "struct" {
		record := &clangStruct{Name: node.Name, Tag: node.TagUsed}
		for i := range node.Inner {
			field := &node.Inner[i]
			if field.Kind != "FieldDecl" {
				continue
			}
			typ := field.Type.DesugaredQualType
			if typ == "" {
				typ = field.Type.QualType
			}
			record.Fields = append(record.Fields, clangField{
				Name: field.Name, Type: typ, BitField: field.IsBitfield,
			})
		}
		structs["struct "+node.Name] = record
	}

	for i := range node.Inner {
		collectStructs(&node.Inner[i], structs, aliases)
	}
}

func dumpRecordLayouts(source, clangPath string, options map[string]any) (map[string]clangRecordLayout, error) {
	args := []string{"-x", "c", "-std=gnu11", "-fsyntax-only", "-Wno-everything", "-fno-color-diagnostics", "-Xclang", "-fdump-record-layouts-complete"}
	for _, dir := range stringList(options["includeDirs"]) {
		args = append(args, "-I", dir)
	}
	for _, define := range stringList(options["defines"]) {
		args = append(args, "-D"+define)
	}
	args = append(args, "-")

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, clangPath, args...)
	cmd.Stdin = strings.NewReader(source)
	output, err := cmd.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("clang record-layout extraction timed out: %w", ctx.Err())
		}
		return nil, fmt.Errorf("clang could not extract C struct layouts: %s", strings.TrimSpace(string(output)))
	}

	layouts := make(map[string]clangRecordLayout)
	var currentKey string
	for _, line := range strings.Split(string(output), "\n") {
		if match := recordHeaderRE.FindStringSubmatch(line); match != nil {
			currentKey = match[1] + " " + strings.TrimSpace(match[2])
			if _, exists := layouts[currentKey]; !exists {
				layouts[currentKey] = clangRecordLayout{}
			}
			continue
		}
		if currentKey == "" {
			continue
		}
		if match := recordFieldRE.FindStringSubmatch(line); match != nil {
			if record := layouts[currentKey]; record.Size == 0 {
				offset, _ := strconv.ParseUint(match[1], 10, 64)
				record.FieldOffsets = append(record.FieldOffsets, uintptr(offset))
				layouts[currentKey] = record
			}
			continue
		}
		if match := recordSizeRE.FindStringSubmatch(line); match != nil {
			record := layouts[currentKey]
			size, _ := strconv.ParseUint(match[1], 10, 64)
			alignment, _ := strconv.ParseUint(match[2], 10, 64)
			record.Size = uintptr(size)
			record.Alignment = uintptr(alignment)
			layouts[currentKey] = record
			currentKey = ""
		}
	}
	return layouts, nil
}

func collectEnumConstants(node *clangASTNode, constants map[string]int64) error {
	// Enum declarations inside function bodies are local implementation details,
	// not part of the imported library's public C API.
	if node.Kind == "FunctionDecl" || node.Kind == "CXXMethodDecl" || node.Kind == "BlockDecl" {
		return nil
	}

	if node.Kind == "EnumDecl" {
		nextValue := int64(0)
		hasNextValue := true
		for i := range node.Inner {
			enumerator := &node.Inner[i]
			if enumerator.Kind != "EnumConstantDecl" || enumerator.Name == "" {
				continue
			}
			if !hasNextValue {
				return fmt.Errorf("C enum %q: implicit value after the maximum signed 64-bit value is unsupported", node.Name)
			}

			value := nextValue
			if explicit, ok := clangEnumConstantValue(enumerator); ok {
				parsed, err := strconv.ParseInt(explicit, 10, 64)
				if err != nil {
					return fmt.Errorf("C enum %q member %s has unsupported value %q: %w", node.Name, enumerator.Name, explicit, err)
				}
				value = parsed
			}
			if previous, exists := constants[enumerator.Name]; exists && previous != value {
				return fmt.Errorf("C enum member %q has conflicting values %d and %d", enumerator.Name, previous, value)
			}
			constants[enumerator.Name] = value

			if value == int64(^uint64(0)>>1) {
				hasNextValue = false
			} else {
				nextValue = value + 1
			}
		}
	}

	for i := range node.Inner {
		if err := collectEnumConstants(&node.Inner[i], constants); err != nil {
			return err
		}
	}
	return nil
}

func clangEnumConstantValue(node *clangASTNode) (string, bool) {
	if len(node.Value) > 0 && string(node.Value) != "null" {
		raw := strings.TrimSpace(string(node.Value))
		if len(raw) > 0 && raw[0] == '"' {
			var value string
			if err := json.Unmarshal(node.Value, &value); err == nil {
				return value, true
			}
			return "", false
		}
		return raw, true
	}
	for i := range node.Inner {
		if value, ok := clangEnumConstantValue(&node.Inner[i]); ok {
			return value, true
		}
	}
	return "", false
}

func collectTypedefs(node *clangASTNode, aliases map[string]string) {
	if (node.Kind == "TypedefDecl" || node.Kind == "TypeAliasDecl") && node.Name != "" {
		target := node.Type.DesugaredQualType
		if target == "" {
			target = node.Type.QualType
		}
		if target != "" && target != node.Name {
			aliases[node.Name] = target
		}
	}

	for i := range node.Inner {
		collectTypedefs(&node.Inner[i], aliases)
	}
}

func collectFunctions(node *clangASTNode, functions *[]clangFunction, seen map[string]bool) {
	if node.Kind == "FunctionDecl" && node.Name != "" && !strings.HasPrefix(node.Name, "__builtin_") && !seen[node.Name] {
		returnType := functionReturnType(node.Type.QualType)
		if returnType != "" {
			declaration := clangFunction{
				Name:       node.Name,
				ReturnType: returnType,
				Variadic:   node.Variadic,
			}
			for i := range node.Inner {
				child := &node.Inner[i]
				if child.Kind == "ParmVarDecl" {
					typ := child.Type.DesugaredQualType
					if typ == "" {
						typ = child.Type.QualType
					}
					declaration.ParamTypes = append(declaration.ParamTypes, typ)
				}
			}
			*functions = append(*functions, declaration)
			seen[node.Name] = true
		}
	}

	for i := range node.Inner {
		collectFunctions(&node.Inner[i], functions, seen)
	}
}

func functionReturnType(functionType string) string {
	functionType = strings.TrimSpace(functionType)
	if functionType == "" {
		return ""
	}

	if index := strings.IndexByte(functionType, '('); index > 0 {
		return strings.TrimSpace(functionType[:index])
	}
	return ""
}

func stringList(value any) []string {
	switch values := value.(type) {
	case []string:
		return values
	case []any:
		result := make([]string, 0, len(values))
		for _, item := range values {
			if text, ok := item.(string); ok {
				result = append(result, text)
			}
		}
		return result
	case string:
		if strings.TrimSpace(values) != "" {
			return []string{values}
		}
	}
	return nil
}
