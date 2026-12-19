package libs

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Leoj030/go-luau/luau"
)

func TranspileFFI(source string) (string, error) {
	source, err := transformNullCoalescing(source)
	if err != nil {
		return "", err
	}
	enums, knownEnums, err := parseTranspilerEnums(source)
	if err != nil {
		return "", err
	}
	structs, knownStructs, _, err := parseTranspilerStructsWithEnums(source, knownEnums)
	if err != nil {
		return "", err
	}
	for name := range knownEnums {
		if knownStructs[name] {
			return "", fmt.Errorf("type name %q is declared as both a struct and an enum", name)
		}
	}

	generatedTypeSource := emitTranspilerCDeclarations(structs, enums)
	declarationsByStart := make(map[int]transpilerSourceDeclaration, len(structs)+len(enums))
	for _, declaration := range structs {
		declarationsByStart[declaration.start] = transpilerSourceDeclaration{
			end: declaration.end, output: emitTranspilerStruct(declaration),
		}
	}
	for _, declaration := range enums {
		declarationsByStart[declaration.start] = transpilerSourceDeclaration{
			end: declaration.end, output: emitTranspilerEnum(declaration),
		}
	}
	return transpileSourceBody(source, knownStructs, generatedTypeSource, declarationsByStart)
}

func transpileSourceBody(source string, knownStructs map[string]bool, generatedTypeSource string, declarationsByStart map[int]transpilerSourceDeclaration) (string, error) {
	var output strings.Builder
	output.Grow(len(source) + 256)

	for i := 0; i < len(source); {
		if declaration, exists := declarationsByStart[i]; exists {
			output.WriteString(declaration.output)
			i = declaration.end
			continue
		}
		if source[i] == '$' {
			interpolated, end, matched, err := parseInterpolatedString(source, i, knownStructs, generatedTypeSource)
			if err != nil {
				return "", err
			}
			if matched {
				output.WriteString(interpolated)
				i = end
				continue
			}
		}
		if source[i] == '-' && i+1 < len(source) && source[i+1] == '-' {
			end := skipLuaComment(source, i)
			output.WriteString(source[i:end])
			i = end
			continue
		}
		if source[i] == '[' {
			if end, ok := skipLongBracketString(source, i); ok {
				output.WriteString(source[i:end])
				i = end
				continue
			}
		}
		if source[i] == '"' || source[i] == '\'' {
			end, err := skipQuotedString(source, i)
			if err != nil {
				return "", err
			}
			output.WriteString(source[i:end])
			i = end
			continue
		}
		if isIdentifierStart(source[i]) && hasWordAt(source, i, "new") &&
			(i == 0 || (!isIdentifierPart(source[i-1]) && source[i-1] != '.')) &&
			(i+len("new") == len(source) || !isIdentifierPart(source[i+len("new")])) {
			construction, end, matched, err := parseTranspilerStructConstruction(source, i, knownStructs)
			if err != nil {
				return "", err
			}
			if matched {
				output.WriteString(construction)
				i = end
				continue
			}
		}
		if isIdentifierStart(source[i]) && hasWordAt(source, i, "ffi") {
			if i > 0 && (isIdentifierPart(source[i-1]) || source[i-1] == '.') {
				output.WriteByte(source[i])
				i++
				continue
			}
			declaration, end, matched, err := parseFFIImport(source, i, generatedTypeSource)
			if err != nil {
				return "", err
			}
			if matched {
				output.WriteString(declaration)
				i = end
				continue
			}
		}
		output.WriteByte(source[i])
		i++
	}
	return output.String(), nil
}

type transpilerSourceDeclaration struct {
	end    int
	output string
}

func CompileFFI(source string) ([]byte, error) {
	transpiled, err := TranspileFFI(source)
	if err != nil {
		return nil, err
	}
	bytecode, err := luau.Compile(transpiled)
	if err != nil {
		return nil, fmt.Errorf("compile transpiled Luau: %w", err)
	}
	return bytecode, nil
}

func parseFFIImport(source string, start int, generatedStructSource string) (string, int, bool, error) {
	i := start + len("ffi")
	i = skipTrivia(source, i)
	if !consumeWord(source, &i, "import") {
		return "", start, false, nil
	}
	i = skipTrivia(source, i)

	name, next, ok := parseIdentifier(source, i)
	if !ok {
		return "", start, false, fmt.Errorf("FFI import at byte %d: expected a variable name", start)
	}
	i = skipTrivia(source, next)
	if !consumeWord(source, &i, "from") {
		return "", start, false, fmt.Errorf("FFI import at byte %d: expected 'from' after %s", start, name)
	}
	i = skipTrivia(source, i)

	path, next, ok, err := parseStringLiteral(source, i)
	if err != nil {
		return "", start, false, fmt.Errorf("FFI import %s: %w", name, err)
	}
	if !ok {
		return "", start, false, fmt.Errorf("FFI import %s: expected a quoted library path", name)
	}
	i = skipTrivia(source, next)
	if i >= len(source) || source[i] != '{' {
		return "", start, false, fmt.Errorf("FFI import %s: expected an options table", name)
	}

	bodyStart := i + 1
	bodyEnd, end, err := findMatchingBrace(source, i)
	if err != nil {
		return "", start, false, fmt.Errorf("FFI import %s: %w", name, err)
	}
	options := strings.TrimSpace(source[bodyStart:bodyEnd])
	if generatedStructSource != "" {
		if options != "" && !strings.HasSuffix(options, ",") {
			options += ","
		}
		if options != "" {
			options += "\n"
		}
		options += "generatedStructSource = " + strconv.Quote(generatedStructSource)
	}

	declaration := fmt.Sprintf("local %s = require(%q).loadLib(%q, {%s})", name, "@infrared/ffi", path, options)
	return declaration, end, true, nil
}

func findMatchingBrace(source string, open int) (int, int, error) {
	depth := 1
	for i := open + 1; i < len(source); {
		switch {
		case source[i] == '[':
			if next, ok := skipLongBracketString(source, i); ok {
				i = next
			} else {
				i++
			}
		case source[i] == '"' || source[i] == '\'':
			next, err := skipQuotedString(source, i)
			if err != nil {
				return 0, 0, err
			}
			i = next
		case source[i] == '-' && i+1 < len(source) && source[i+1] == '-':
			i = skipLuaComment(source, i)
		case source[i] == '{':
			depth++
			i++
		case source[i] == '}':
			depth--
			if depth == 0 {
				return i, i + 1, nil
			}
			i++
		default:
			i++
		}
	}
	return 0, 0, fmt.Errorf("unterminated options block")
}

func skipTrivia(source string, i int) int {
	for i < len(source) {
		if source[i] == ' ' || source[i] == '\t' || source[i] == '\r' || source[i] == '\n' {
			i++
			continue
		}
		if source[i] == '-' && i+1 < len(source) && source[i+1] == '-' {
			i = skipLuaComment(source, i)
			continue
		}
		break
	}
	return i
}

func skipLuaComment(source string, i int) int {
	if i+1 >= len(source) || source[i] != '-' || source[i+1] != '-' {
		return i
	}
	i += 2
	if i < len(source) && source[i] == '[' {
		level, ok := longBracketLevel(source, i)
		if ok {
			contentStart := i + level + 2
			closing := "]" + strings.Repeat("=", level) + "]"
			if offset := strings.Index(source[contentStart:], closing); offset >= 0 {
				return contentStart + offset + len(closing)
			}
			return len(source)
		}
	}
	if end := strings.IndexByte(source[i:], '\n'); end >= 0 {
		return i + end + 1
	}
	return len(source)
}

func skipQuotedString(source string, start int) (int, error) {
	quote := source[start]
	for i := start + 1; i < len(source); i++ {
		if source[i] == '\\' {
			i++
			continue
		}
		if source[i] == quote {
			return i + 1, nil
		}
	}
	return 0, fmt.Errorf("unterminated string at byte %d", start)
}

func parseStringLiteral(source string, start int) (string, int, bool, error) {
	if start >= len(source) || (source[start] != '"' && source[start] != '\'') {
		return "", start, false, nil
	}
	end, err := skipQuotedString(source, start)
	if err != nil {
		return "", start, true, err
	}
	literal := source[start:end]
	if literal[0] == '"' {
		value, err := strconv.Unquote(literal)
		return value, end, true, err
	}
	inner := literal[1 : len(literal)-1]
	inner = strings.ReplaceAll(inner, "\\'", "'")
	inner = strings.ReplaceAll(inner, "\"", "\\\"")
	value, err := strconv.Unquote("\"" + inner + "\"")
	return value, end, true, err
}

func consumeWord(source string, index *int, word string) bool {
	if !hasWordAt(source, *index, word) {
		return false
	}
	end := *index + len(word)
	if end < len(source) && isIdentifierPart(source[end]) {
		return false
	}
	*index = end
	return true
}

func hasWordAt(source string, index int, word string) bool {
	return index >= 0 && index+len(word) <= len(source) && source[index:index+len(word)] == word
}

func parseIdentifier(source string, start int) (string, int, bool) {
	if start >= len(source) || !isIdentifierStart(source[start]) {
		return "", start, false
	}
	end := start + 1
	for end < len(source) && isIdentifierPart(source[end]) {
		end++
	}
	return source[start:end], end, true
}

func isIdentifierStart(value byte) bool {
	return value == '_' || (value >= 'a' && value <= 'z') || (value >= 'A' && value <= 'Z')
}

func isIdentifierPart(value byte) bool {
	return isIdentifierStart(value) || (value >= '0' && value <= '9')
}

func skipLongBracketString(source string, start int) (int, bool) {
	level, ok := longBracketLevel(source, start)
	if !ok {
		return start, false
	}
	contentStart := start + level + 2
	closing := "]" + strings.Repeat("=", level) + "]"
	if offset := strings.Index(source[contentStart:], closing); offset >= 0 {
		return contentStart + offset + len(closing), true
	}
	return len(source), true
}

func longBracketLevel(source string, start int) (int, bool) {
	if start >= len(source) || source[start] != '[' {
		return 0, false
	}
	i := start + 1
	for i < len(source) && source[i] == '=' {
		i++
	}
	if i < len(source) && source[i] == '[' {
		return i - start - 1, true
	}
	return 0, false
}
