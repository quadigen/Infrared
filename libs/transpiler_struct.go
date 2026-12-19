package libs

import (
	"fmt"
	"strconv"
	"strings"
)

type transpilerStructField struct {
	name        string
	sourceType  string
	defaultExpr string
	cType       string
	arraySuffix string
}

type transpilerStruct struct {
	name   string
	fields []transpilerStructField
	start  int
	end    int
}

var transpilerCKeywords = map[string]bool{
	"auto": true, "break": true, "case": true, "char": true, "const": true,
	"continue": true, "default": true, "do": true, "double": true, "else": true,
	"enum": true, "extern": true, "float": true, "for": true, "goto": true,
	"if": true, "inline": true, "int": true, "long": true, "register": true,
	"restrict": true, "return": true, "short": true, "signed": true, "sizeof": true,
	"static": true, "struct": true, "switch": true, "typedef": true, "union": true,
	"unsigned": true, "void": true, "volatile": true, "while": true, "_Bool": true,
}

var transpilerLuauKeywords = map[string]bool{
	"and": true, "break": true, "do": true, "else": true, "elseif": true,
	"end": true, "false": true, "for": true, "function": true, "if": true,
	"in": true, "local": true, "nil": true, "not": true, "or": true,
	"repeat": true, "return": true, "then": true, "true": true, "until": true,
	"while": true,
}

// parseTranspilerStructs finds Alloy-style struct blocks while ignoring
// comments and strings. The returned C declarations are supplied to Clang by
// the FFI import transpilation pass.
func parseTranspilerStructs(source string) ([]transpilerStruct, map[string]bool, string, error) {
	return parseTranspilerStructsWithEnums(source, nil)
}

func parseTranspilerStructsWithEnums(source string, knownEnums map[string]bool) ([]transpilerStruct, map[string]bool, string, error) {
	var declarations []transpilerStruct
	known := make(map[string]bool)

	for i := 0; i < len(source); {
		switch {
		case source[i] == '-' && i+1 < len(source) && source[i+1] == '-':
			i = skipLuaComment(source, i)
			continue
		case source[i] == '[':
			if end, ok := skipLongBracketString(source, i); ok {
				i = end
				continue
			}
		case source[i] == '"' || source[i] == '\'':
			end, err := skipQuotedString(source, i)
			if err != nil {
				return nil, nil, "", err
			}
			i = end
			continue
		}

		if isIdentifierStart(source[i]) && isTranspilerDeclarationStart(source, i, "struct") {
			declaration, err := parseTranspilerStruct(source, i)
			if err != nil {
				return nil, nil, "", err
			}
			if known[declaration.name] {
				return nil, nil, "", fmt.Errorf("duplicate struct declaration %q", declaration.name)
			}
			known[declaration.name] = true
			declarations = append(declarations, declaration)
			i = declaration.end
			continue
		}
		i++
	}

	defined := make(map[string]bool)
	for i := range declarations {
		for j := range declarations[i].fields {
			field := &declarations[i].fields[j]
			cType, arraySuffix, referenced, pointer, err := transpilerCFieldType(field.sourceType, known, knownEnums)
			if err != nil {
				return nil, nil, "", fmt.Errorf("struct %s field %s: %w", declarations[i].name, field.name, err)
			}
			if referenced != "" && !pointer && !defined[referenced] {
				return nil, nil, "", fmt.Errorf("struct %s field %s uses %s by value before it is declared; declare %s first", declarations[i].name, field.name, referenced, referenced)
			}
			field.cType = cType
			field.arraySuffix = arraySuffix
		}
		defined[declarations[i].name] = true
	}

	return declarations, known, emitTranspilerCStructs(declarations), nil
}

func parseTranspilerStruct(source string, start int) (transpilerStruct, error) {
	var result transpilerStruct
	result.start = start

	i := skipTrivia(source, start+len("struct"))
	name, next, ok := parseIdentifier(source, i)
	if !ok {
		return result, fmt.Errorf("struct at byte %d: expected a name", start)
	}
	if transpilerCKeywords[name] || transpilerLuauKeywords[name] {
		return result, fmt.Errorf("struct at byte %d: %q is a reserved language keyword", start, name)
	}
	result.name = name

	lineEnd := strings.IndexByte(source[next:], '\n')
	if lineEnd < 0 {
		return result, fmt.Errorf("struct %s: expected fields and a closing 'end'", name)
	}
	lineEnd += next
	if trailing := strings.TrimSpace(stripTranspilerLineComment(source[next:lineEnd])); trailing != "" && trailing != "\r" {
		return result, fmt.Errorf("struct %s: expected a newline after the declaration name", name)
	}

	position := lineEnd + 1
	for position <= len(source) {
		nextLine := strings.IndexByte(source[position:], '\n')
		lineEnd := len(source)
		hasNewline := false
		if nextLine >= 0 {
			lineEnd = position + nextLine
			hasNewline = true
		}

		line := strings.TrimSpace(stripTranspilerLineComment(source[position:lineEnd]))
		if line == "end" {
			result.end = lineEnd
			if hasNewline {
				result.end++
			}
			if len(result.fields) == 0 {
				return result, fmt.Errorf("struct %s: empty structs are not supported", name)
			}
			return result, nil
		}
		if line != "" {
			field, err := parseTranspilerStructField(line)
			if err != nil {
				return result, fmt.Errorf("struct %s: %w", name, err)
			}
			for _, previous := range result.fields {
				if previous.name == field.name {
					return result, fmt.Errorf("struct %s: duplicate field %q", name, field.name)
				}
			}
			result.fields = append(result.fields, field)
		}

		if !hasNewline {
			break
		}
		position = lineEnd + 1
	}
	return result, fmt.Errorf("struct %s: missing closing 'end'", name)
}

func parseTranspilerStructField(line string) (transpilerStructField, error) {
	var field transpilerStructField

	colon := strings.IndexByte(line, ':')
	if colon < 0 {
		return field, fmt.Errorf("expected field declaration 'name: type'")
	}
	name := strings.TrimSpace(line[:colon])
	if !validTranspilerIdentifier(name) {
		return field, fmt.Errorf("invalid field name %q", name)
	}
	if transpilerCKeywords[name] {
		return field, fmt.Errorf("field name %q is a reserved C keyword", name)
	}

	specification := strings.TrimSpace(line[colon+1:])
	equals := strings.IndexByte(specification, '=')
	if equals >= 0 {
		field.defaultExpr = strings.TrimSpace(specification[equals+1:])
		specification = strings.TrimSpace(specification[:equals])
		if field.defaultExpr == "" {
			return field, fmt.Errorf("field %s has an empty default value", name)
		}
	}
	if specification == "" {
		return field, fmt.Errorf("field %s has no type", name)
	}

	field.name = name
	field.sourceType = strings.Join(strings.Fields(specification), "")
	return field, nil
}

func validTranspilerIdentifier(value string) bool {
	if value == "" || !isIdentifierStart(value[0]) {
		return false
	}
	for i := 1; i < len(value); i++ {
		if !isIdentifierPart(value[i]) {
			return false
		}
	}
	return true
}

func stripTranspilerLineComment(line string) string {
	var quote byte
	for i := 0; i+1 < len(line); i++ {
		value := line[i]
		if quote != 0 {
			if value == '\\' {
				i++
			} else if value == quote {
				quote = 0
			}
			continue
		}
		if value == '"' || value == '\'' {
			quote = value
			continue
		}
		if value == '-' && line[i+1] == '-' {
			return line[:i]
		}
	}
	return line
}

func transpilerCFieldType(sourceType string, known, knownEnums map[string]bool) (cType, arraySuffix, referenced string, pointer bool, err error) {
	value := strings.TrimSpace(sourceType)
	if open := strings.LastIndexByte(value, '['); open >= 0 && strings.HasSuffix(value, "]") {
		count, parseErr := strconv.Atoi(value[open+1 : len(value)-1])
		if parseErr != nil || count < 1 || count > 4096 {
			return "", "", "", false, fmt.Errorf("invalid fixed array type %q (length must be 1..4096)", sourceType)
		}
		arraySuffix = fmt.Sprintf("[%d]", count)
		value = strings.TrimSpace(value[:open])
	}

	value = strings.ReplaceAll(value, " ", "")
	pointer = strings.HasSuffix(value, "*")
	if pointer {
		value = strings.TrimSuffix(value, "*")
	}

	builtins := map[string]string{
		"i8": "signed char", "int8": "signed char", "s8": "signed char",
		"u8": "unsigned char", "uint8": "unsigned char",
		"i16": "short", "int16": "short", "s16": "short",
		"u16": "unsigned short", "uint16": "unsigned short",
		"i32": "int", "int32": "int", "s32": "int",
		"u32": "unsigned int", "uint32": "unsigned int",
		"i64": "long long", "int64": "long long", "s64": "long long",
		"u64": "unsigned long long", "uint64": "unsigned long long",
		"f32": "float", "float": "float",
		"f64": "double", "double": "double", "number": "double",
		"bool": "_Bool", "boolean": "_Bool",
		"string": "const char *", "ptr": "void *",
		"char": "char", "int": "int", "uint": "unsigned int",
	}

	if mapped, exists := builtins[value]; exists {
		if pointer {
			if value == "string" || value == "ptr" {
				return "", "", "", false, fmt.Errorf("type %q is already a pointer", sourceType)
			}
			mapped += " *"
		}
		if arraySuffix != "" && (strings.Contains(mapped, "*")) {
			return "", "", "", false, fmt.Errorf("fixed arrays of pointer fields are not supported yet")
		}
		return mapped, arraySuffix, "", pointer, nil
	}

	if knownEnums[value] {
		if pointer {
			if arraySuffix != "" {
				return "", "", "", false, fmt.Errorf("fixed arrays of pointer fields are not supported yet")
			}
			return value + " *", "", "", true, nil
		}
		return value, arraySuffix, "", false, nil
	}

	if !validTranspilerIdentifier(value) || !known[value] {
		return "", "", "", false, fmt.Errorf("unsupported field type %q; use a supported scalar, enum, pointer, fixed array, or previously declared struct", sourceType)
	}
	if pointer {
		if arraySuffix != "" {
			return "", "", "", false, fmt.Errorf("fixed arrays of pointer fields are not supported yet")
		}
		return value + " *", "", value, true, nil
	}
	return value, arraySuffix, value, false, nil
}

func emitTranspilerCStructs(declarations []transpilerStruct) string {
	if len(declarations) == 0 {
		return ""
	}
	var output strings.Builder
	for _, declaration := range declarations {
		fmt.Fprintf(&output, "typedef struct %s %s;\n", declaration.name, declaration.name)
	}
	output.WriteByte('\n')
	for _, declaration := range declarations {
		fmt.Fprintf(&output, "struct %s {\n", declaration.name)
		for _, field := range declaration.fields {
			fmt.Fprintf(&output, "    %s %s%s;\n", field.cType, field.name, field.arraySuffix)
		}
		output.WriteString("};\n")
	}
	return output.String()
}

func emitTranspilerStruct(declaration transpilerStruct) string {
	var output strings.Builder
	name := declaration.name
	fmt.Fprintf(&output, "local %s = {}\n", name)
	fmt.Fprintf(&output, "%s.__index = %s\n", name, name)
	fmt.Fprintf(&output, "function %s.new(fields)\n", name)
	output.WriteString("    fields = fields or {}\n")

	for _, field := range declaration.fields {
		localName := fmt.Sprintf("__infrared_%s_%s", name, field.name)
		fmt.Fprintf(&output, "    local %s = fields[%q]\n", localName, field.name)
		output.WriteString("    if ")
		output.WriteString(localName)
		output.WriteString(" == nil then\n")
		if field.defaultExpr != "" {
			fmt.Fprintf(&output, "        %s = %s\n", localName, field.defaultExpr)
		} else {
			fmt.Fprintf(&output, "        error(%q, 2)\n", "missing required field "+name+"."+field.name)
		}
		output.WriteString("    end\n")
	}

	output.WriteString("    for key in pairs(fields) do\n")
	output.WriteString("        if ")
	for i, field := range declaration.fields {
		if i > 0 {
			output.WriteString(" and ")
		}
		fmt.Fprintf(&output, "key ~= %q", field.name)
	}
	fmt.Fprintf(&output, " then error(\"unknown field in %s: \" .. tostring(key), 2) end\n", name)
	output.WriteString("    end\n")

	output.WriteString("    return setmetatable({\n")
	for _, field := range declaration.fields {
		fmt.Fprintf(&output, "        [%q] = __infrared_%s_%s,\n", field.name, name, field.name)
	}
	fmt.Fprintf(&output, "    }, %s)\n", name)
	output.WriteString("end\n")
	return output.String()
}

func parseTranspilerStructConstruction(source string, start int, known map[string]bool) (string, int, bool, error) {
	i := skipTrivia(source, start+len("new"))
	name, next, ok := parseIdentifier(source, i)
	if !ok || !known[name] {
		return "", start, false, nil
	}
	i = skipTrivia(source, next)
	if i >= len(source) || source[i] != '{' {
		return "", start, false, nil
	}
	bodyEnd, end, err := findMatchingBrace(source, i)
	if err != nil {
		return "", start, false, fmt.Errorf("constructor for %s: %w", name, err)
	}
	return name + ".new({" + source[i+1:bodyEnd] + "})", end, true, nil
}
