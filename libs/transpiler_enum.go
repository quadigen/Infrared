package libs

import (
	"fmt"
	"math/big"
	"strings"
)

type transpilerEnumValue struct {
	name  string
	value int32
}

type transpilerEnum struct {
	name   string
	values []transpilerEnumValue
	start  int
	end    int
}

// parseTranspilerEnums finds enum blocks without interpreting comments or
// strings as declarations. Values are restricted to 32-bit integer literals so
// the Luau constants and the generated C enum always have identical values.
func parseTranspilerEnums(source string) ([]transpilerEnum, map[string]bool, error) {
	var declarations []transpilerEnum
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
				return nil, nil, err
			}
			i = end
			continue
		}

		if isIdentifierStart(source[i]) && isTranspilerDeclarationStart(source, i, "enum") {
			declaration, err := parseTranspilerEnum(source, i)
			if err != nil {
				return nil, nil, err
			}
			if known[declaration.name] {
				return nil, nil, fmt.Errorf("duplicate enum declaration %q", declaration.name)
			}
			known[declaration.name] = true
			declarations = append(declarations, declaration)
			i = declaration.end
			continue
		}
		i++
	}

	return declarations, known, nil
}

func parseTranspilerEnum(source string, start int) (transpilerEnum, error) {
	var result transpilerEnum
	result.start = start

	i := skipTrivia(source, start+len("enum"))
	name, next, ok := parseIdentifier(source, i)
	if !ok {
		return result, fmt.Errorf("enum at byte %d: expected a name", start)
	}
	if transpilerCKeywords[name] || transpilerLuauKeywords[name] {
		return result, fmt.Errorf("enum at byte %d: %q is a reserved language keyword", start, name)
	}
	result.name = name

	lineEnd := strings.IndexByte(source[next:], '\n')
	if lineEnd < 0 {
		return result, fmt.Errorf("enum %s: expected values and a closing 'end'", name)
	}
	lineEnd += next
	if trailing := strings.TrimSpace(stripTranspilerLineComment(source[next:lineEnd])); trailing != "" && trailing != "\r" {
		return result, fmt.Errorf("enum %s: expected a newline after the declaration name", name)
	}

	nextValue := big.NewInt(0)
	seen := make(map[string]bool)
	seenValues := make(map[string]*big.Int)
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
			if len(result.values) == 0 {
				return result, fmt.Errorf("enum %s: empty enums are not supported", name)
			}
			return result, nil
		}
		if line != "" {
			line = strings.TrimSpace(strings.TrimSuffix(line, ","))
			parts := strings.SplitN(line, "=", 2)
			valueName := strings.TrimSpace(parts[0])
			if !validTranspilerIdentifier(valueName) {
				return result, fmt.Errorf("enum %s: invalid value name %q", name, valueName)
			}
			if transpilerCKeywords[valueName] || transpilerLuauKeywords[valueName] {
				return result, fmt.Errorf("enum %s: %q is a reserved language keyword", name, valueName)
			}
			if seen[valueName] {
				return result, fmt.Errorf("enum %s: duplicate value %q", name, valueName)
			}
			seen[valueName] = true

			value := new(big.Int).Set(nextValue)
			if len(parts) == 2 {
				expression := strings.TrimSpace(parts[1])
				if expression == "" {
					return result, fmt.Errorf("enum %s: value %s has an empty initializer", name, valueName)
				}
				parsed, err := evaluateTranspilerEnumExpression(expression, seenValues)
				if err != nil {
					return result, fmt.Errorf("enum %s: value %s: %w", name, valueName, err)
				}
				value = parsed
			}
			minimum := big.NewInt(-1 << 31)
			maximum := big.NewInt(1<<31 - 1)
			if value.Cmp(minimum) < 0 || value.Cmp(maximum) > 0 {
				return result, fmt.Errorf("enum %s: value %s exceeds the signed 32-bit range", name, valueName)
			}
			value32 := int32(value.Int64())
			result.values = append(result.values, transpilerEnumValue{
				name: valueName, value: value32,
			})
			seenValues[valueName] = new(big.Int).Set(value)
			nextValue = new(big.Int).Add(value, big.NewInt(1))
		}

		if !hasNewline {
			break
		}
		position = lineEnd + 1
	}
	return result, fmt.Errorf("enum %s: missing closing 'end'", name)
}

func emitTranspilerEnum(declaration transpilerEnum) string {
	var output strings.Builder
	fmt.Fprintf(&output, "local %s = {\n", declaration.name)
	for _, value := range declaration.values {
		fmt.Fprintf(&output, "    %s = %d,\n", value.name, value.value)
	}
	output.WriteString("}\n")
	return output.String()
}

func emitTranspilerCEnums(declarations []transpilerEnum) string {
	if len(declarations) == 0 {
		return ""
	}
	var output strings.Builder
	for _, declaration := range declarations {
		fmt.Fprintf(&output, "enum %s {\n", declaration.name)
		for _, value := range declaration.values {
			fmt.Fprintf(&output, "    %s_%s = %d,\n", declaration.name, value.name, value.value)
		}
		output.WriteString("};\n")
	}
	output.WriteByte('\n')
	for _, declaration := range declarations {
		fmt.Fprintf(&output, "typedef enum %s %s;\n", declaration.name, declaration.name)
	}
	return output.String()
}

func isTranspilerDeclarationStart(source string, index int, word string) bool {
	if !hasWordAt(source, index, word) ||
		(index > 0 && (isIdentifierPart(source[index-1]) || source[index-1] == '.')) {
		return false
	}
	end := index + len(word)
	if end < len(source) && isIdentifierPart(source[end]) {
		return false
	}
	lineStart := strings.LastIndexByte(source[:index], '\n') + 1
	return strings.TrimSpace(source[lineStart:index]) == ""
}

func emitTranspilerCDeclarations(structs []transpilerStruct, enums []transpilerEnum) string {
	var output strings.Builder
	enumSource := emitTranspilerCEnums(enums)
	if enumSource != "" {
		output.WriteString(enumSource)
		output.WriteByte('\n')
	}
	output.WriteString(emitTranspilerCStructs(structs))
	return output.String()
}
