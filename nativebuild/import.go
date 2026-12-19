package nativebuild

import (
	"fmt"
	"path"
	"strconv"
	"strings"
	"unicode"
)

type Import struct {
	Alias         string
	Source        string
	CMakeArgs     []string
	Headers       []string
	IncludeDirs   []string
	Defines       []string
	Library       string
	BuildTarget   string
	HeaderOnly    bool
	Language      string
	LinkLibraries []string
	Start         int
	End           int
	LineStart     int
	Indent        string
}

func ParseImports(source string) ([]Import, error) {
	var imports []Import
	for index := 0; index < len(source); {
		switch {
		case source[index] == '-' && index+1 < len(source) && source[index+1] == '-':
			index = skipComment(source, index)
			continue
		case source[index] == '"' || source[index] == '\'':
			next, err := skipQuoted(source, index)
			if err != nil {
				return nil, err
			}
			index = next
			continue
		case source[index] == '[':
			if next, ok := skipLongString(source, index); ok {
				index = next
				continue
			}
		}

		if !isIdentifierStart(source[index]) || !hasWord(source, index, "import") {
			index++
			continue
		}
		if index > 0 && (isIdentifierPart(source[index-1]) || source[index-1] == '.') {
			index++
			continue
		}

		open := skipSpace(source, index+len("import"))
		if open >= len(source) || source[open] != '(' {
			index++
			continue
		}
		end, err := matching(source, open, '(', ')')
		if err != nil {
			return nil, fmt.Errorf("native import at byte %d: %w", index, err)
		}

		cursor := skipSpace(source, open+1)
		repo, next, ok, err := parseString(source, cursor)
		if err != nil {
			return nil, fmt.Errorf("native import at byte %d: %w", index, err)
		}
		if !ok {
			index = end
			continue
		}

		lineStart := strings.LastIndex(source[:index], "\n") + 1
		prefix := source[lineStart:index]
		indent, alias, bound := parseLocalBinding(prefix)
		if !bound {
			return nil, fmt.Errorf("native import %q must be assigned to a local variable, for example local %s = import(%q)", repo, suggestedAlias(repo), repo)
		}

		item := Import{
			Alias:     alias,
			Source:    repo,
			Start:     index,
			End:       end,
			LineStart: lineStart,
			Indent:    indent,
		}
		argStart := skipSpace(source, next)
		if argStart < end-1 && source[argStart] == ',' {
			argStart = skipSpace(source, argStart+1)
			if err := parseImportOptions(source, argStart, end-1, &item); err != nil {
				return nil, fmt.Errorf("native import %s: %w", item.Alias, err)
			}
		}
		imports = append(imports, item)
		index = end
	}
	return imports, nil
}

func RewriteImports(source string, artifacts map[string]Artifact) (string, error) {
	imports, err := ParseImports(source)
	if err != nil {
		return "", err
	}
	if len(imports) == 0 {
		return source, nil
	}

	var output strings.Builder
	output.Grow(len(source) + len(imports)*160)
	cursor := 0
	for _, item := range imports {
		artifact, ok := artifacts[item.Alias]
		if !ok {
			for _, candidate := range artifacts {
				if sameSource(candidate.Source, item.Source) {
					artifact = candidate
					ok = true
					break
				}
			}
		}
		if !ok {
			return "", fmt.Errorf("native import %q (%s) has not been built", item.Alias, item.Source)
		}
		if !sameSource(artifact.Source, item.Source) {
			return "", fmt.Errorf("native import %s references %q, but its build artifact came from %q", item.Alias, item.Source, artifact.Source)
		}

		headers := chooseStrings(item.Headers, artifact.Headers)
		includeDirs := chooseStrings(artifact.IncludeDirs, item.IncludeDirs)
		defines := chooseStrings(item.Defines, artifact.Defines)
		if len(headers) == 0 {
			return "", fmt.Errorf("native import %s has no C headers; add headers = [...] to infrared.toml", item.Alias)
		}

		options := make([]string, 0, 3)
		options = append(options, "headers = "+quoteArray(headers))
		if len(includeDirs) > 0 {
			options = append(options, "includeDirs = "+quoteArray(includeDirs))
		}
		if len(defines) > 0 {
			options = append(options, "defines = "+quoteArray(defines))
		}

		output.WriteString(source[cursor:item.LineStart])
		output.WriteString(item.Indent)
		output.WriteString(fmt.Sprintf("ffi import %s from %q {%s}", item.Alias, "@native/"+item.Alias, strings.Join(options, ", ")))
		cursor = item.End
	}
	output.WriteString(source[cursor:])
	return output.String(), nil
}

func parseImportOptions(source string, start, end int, item *Import) error {
	if start >= end {
		return nil
	}
	if source[start] == '{' {
		tableEnd, err := matching(source, start, '{', '}')
		if err != nil {
			return err
		}
		if tableEnd > end {
			return fmt.Errorf("unterminated options table")
		}
		table := source[start:tableEnd]
		if err := parseOptionTable(source[start+1:tableEnd-1], item); err == nil {
			return nil
		}
		values, err := parseStringArrayValue(table)
		if err != nil {
			return fmt.Errorf("expected an options table or an array of CMake arguments")
		}
		item.CMakeArgs = append(item.CMakeArgs, values...)
		return nil
	}

	nameEnd := start
	for nameEnd < end && isIdentifierPart(source[nameEnd]) {
		nameEnd++
	}
	name := source[start:nameEnd]
	parsedName, parsedEnd, validName := parseIdentifier(name, 0)
	if !validName || parsedEnd != len(name) || parsedName != name {
		return fmt.Errorf("expected a CMake argument table or local variable")
	}
	value, ok := findLocalTable(source[:start], name)
	if !ok {
		return fmt.Errorf("could not resolve local CMake argument table %q; use a literal table or define local %s = {...} before import()", name, name)
	}
	if err := parseOptionTable(value[1:len(value)-1], item); err == nil {
		return nil
	}
	values, err := parseStringArrayValue(value)
	if err != nil {
		return fmt.Errorf("%s must be a CMake argument array or an options table", name)
	}
	item.CMakeArgs = append(item.CMakeArgs, values...)
	return nil
}

func parseOptionTable(table string, item *Import) error {
	for index := 0; index < len(table); {
		index = skipSpaceAndSeparators(table, index)
		if index >= len(table) {
			break
		}
		key, next, ok := parseIdentifier(table, index)
		if !ok {
			return fmt.Errorf("expected an option name near %q", table[index:])
		}
		index = skipSpace(table, next)
		if index >= len(table) || table[index] != '=' {
			return fmt.Errorf("expected '=' after option %q", key)
		}
		valueStart := skipSpace(table, index+1)
		valueEnd := valueStart
		if valueStart < len(table) && table[valueStart] == '{' {
			valueEnd, _ = matching(table, valueStart, '{', '}')
		} else if valueStart < len(table) && (table[valueStart] == '"' || table[valueStart] == '\'') {
			valueEnd, _ = skipQuoted(table, valueStart)
		} else {
			for valueEnd < len(table) && table[valueEnd] != ',' && table[valueEnd] != '\n' {
				valueEnd++
			}
		}
		if valueEnd <= valueStart {
			return fmt.Errorf("invalid value for option %q", key)
		}
		value := strings.TrimSpace(table[valueStart:valueEnd])
		switch strings.ToLower(key) {
		case "cmake_args", "cmakeargs", "cmakelist_arguments", "cmakelistarguments":
			values, err := parseStringArrayValue(value)
			if err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
			item.CMakeArgs = append(item.CMakeArgs, values...)
		case "headers":
			values, err := parseStringArrayValue(value)
			if err != nil {
				return fmt.Errorf("headers: %w", err)
			}
			item.Headers = values
		case "include_dirs", "includedirs", "include_directories":
			values, err := parseStringArrayValue(value)
			if err != nil {
				return fmt.Errorf("include_dirs: %w", err)
			}
			item.IncludeDirs = values
		case "defines":
			values, err := parseStringArrayValue(value)
			if err != nil {
				return fmt.Errorf("defines: %w", err)
			}
			item.Defines = values
		case "library":
			value, err := parseScalarString(value)
			if err != nil {
				return fmt.Errorf("library: %w", err)
			}
			item.Library = value
		case "build_target", "buildtarget":
			value, err := parseScalarString(value)
			if err != nil {
				return fmt.Errorf("build_target: %w", err)
			}
			item.BuildTarget = value
		case "header_only", "headeronly":
			headerOnly, err := strconv.ParseBool(strings.TrimSpace(value))
			if err != nil {
				return fmt.Errorf("header_only must be true or false")
			}
			item.HeaderOnly = headerOnly
		case "language":
			language, err := parseScalarString(value)
			if err != nil {
				return fmt.Errorf("language: %w", err)
			}
			item.Language = strings.ToLower(language)
		case "link_libraries", "linklibraries":
			values, err := parseStringArrayValue(value)
			if err != nil {
				return fmt.Errorf("link_libraries: %w", err)
			}
			item.LinkLibraries = values
		}
		index = valueEnd
	}
	return nil
}

func parseStringArrayValue(value string) ([]string, error) {
	if !strings.HasPrefix(strings.TrimSpace(value), "{") {
		if scalar, err := parseScalarString(value); err == nil {
			return []string{scalar}, nil
		}
		return nil, fmt.Errorf("expected a string array")
	}
	end, err := matching(value, 0, '{', '}')
	if err != nil {
		return nil, err
	}
	if end != len(value) {
		return nil, fmt.Errorf("unexpected text after string array")
	}
	var values []string
	for index := 1; index < end-1; {
		index = skipSpaceAndSeparators(value, index)
		if index >= end-1 {
			break
		}
		entry, next, ok, err := parseString(value, index)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("expected a quoted string in array")
		}
		values = append(values, entry)
		index = next
	}
	return values, nil
}

func parseScalarString(value string) (string, error) {
	result, next, ok, err := parseString(strings.TrimSpace(value), 0)
	if err != nil {
		return "", err
	}
	if !ok || skipSpace(strings.TrimSpace(value), next) != len(strings.TrimSpace(value)) {
		return "", fmt.Errorf("expected a quoted string")
	}
	return result, nil
}

func matching(source string, start int, open, close byte) (int, error) {
	depth := 0
	for index := start; index < len(source); {
		switch {
		case source[index] == '-' && index+1 < len(source) && source[index+1] == '-':
			index = skipComment(source, index)
		case source[index] == '"' || source[index] == '\'':
			next, err := skipQuoted(source, index)
			if err != nil {
				return 0, err
			}
			index = next
		case source[index] == '[':
			if next, ok := skipLongString(source, index); ok {
				index = next
			} else {
				index++
			}
		case source[index] == open:
			depth++
			index++
		case source[index] == close:
			depth--
			index++
			if depth == 0 {
				return index, nil
			}
		default:
			index++
		}
	}
	return 0, fmt.Errorf("unterminated %q block", open)
}

func parseString(source string, start int) (string, int, bool, error) {
	if start >= len(source) || (source[start] != '"' && source[start] != '\'') {
		return "", start, false, nil
	}
	end, err := skipQuoted(source, start)
	if err != nil {
		return "", start, true, err
	}
	if source[start] == '"' {
		value, err := strconv.Unquote(source[start:end])
		return value, end, true, err
	}
	value := source[start+1 : end-1]
	value = strings.ReplaceAll(value, "\\'", "'")
	return value, end, true, nil
}

func skipQuoted(source string, start int) (int, error) {
	quote := source[start]
	for index := start + 1; index < len(source); index++ {
		if source[index] == '\\' {
			index++
			continue
		}
		if source[index] == quote {
			return index + 1, nil
		}
	}
	return 0, fmt.Errorf("unterminated string at byte %d", start)
}

func skipComment(source string, start int) int {
	if end := strings.IndexByte(source[start:], '\n'); end >= 0 {
		return start + end + 1
	}
	return len(source)
}

func skipLongString(source string, start int) (int, bool) {
	if start >= len(source) || source[start] != '[' {
		return start, false
	}
	index := start + 1
	for index < len(source) && source[index] == '=' {
		index++
	}
	if index >= len(source) || source[index] != '[' {
		return start, false
	}
	level := index - start - 1
	closing := "]" + strings.Repeat("=", level) + "]"
	if offset := strings.Index(source[index+1:], closing); offset >= 0 {
		return index + 1 + offset + len(closing), true
	}
	return len(source), true
}

func skipSpace(source string, index int) int {
	for index < len(source) && unicode.IsSpace(rune(source[index])) {
		index++
	}
	return index
}

func skipSpaceAndSeparators(source string, index int) int {
	for index < len(source) {
		if unicode.IsSpace(rune(source[index])) || source[index] == ',' || source[index] == ';' {
			index++
			continue
		}
		if source[index] == '-' && index+1 < len(source) && source[index+1] == '-' {
			index = skipComment(source, index)
			continue
		}
		break
	}
	return index
}

func parseIdentifier(source string, index int) (string, int, bool) {
	if index >= len(source) || !isIdentifierStart(source[index]) {
		return "", index, false
	}
	end := index + 1
	for end < len(source) && isIdentifierPart(source[end]) {
		end++
	}
	return source[index:end], end, true
}

func hasWord(source string, index int, word string) bool {
	if index < 0 || index+len(word) > len(source) || source[index:index+len(word)] != word {
		return false
	}
	return index+len(word) == len(source) || !isIdentifierPart(source[index+len(word)])
}

func isIdentifierStart(value byte) bool {
	return value == '_' || (value >= 'a' && value <= 'z') || (value >= 'A' && value <= 'Z')
}

func isIdentifierPart(value byte) bool {
	return isIdentifierStart(value) || (value >= '0' && value <= '9')
}

func chooseStrings(primary, fallback []string) []string {
	if len(primary) > 0 {
		return primary
	}
	return fallback
}

func quoteArray(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		quoted = append(quoted, strconv.Quote(value))
	}
	return "{" + strings.Join(quoted, ", ") + "}"
}

func sameSource(left, right string) bool {
	normalize := func(value string) string {
		value = strings.TrimSpace(value)
		value = strings.TrimPrefix(value, "git+")
		value = strings.TrimPrefix(value, "https://")
		value = strings.TrimPrefix(value, "http://")
		value = strings.TrimPrefix(value, "git@github.com:")
		value = strings.TrimPrefix(value, "github.com/")
		value = strings.TrimLeft(value, "/")
		value = strings.TrimSuffix(value, ".git")
		value = strings.TrimSuffix(value, "/")
		return strings.ToLower(value)
	}
	return normalize(left) == normalize(right)
}

func suggestedAlias(source string) string {
	source = strings.TrimSuffix(source, ".git")
	base := path.Base(strings.TrimSuffix(source, "/"))
	base = strings.TrimSuffix(base, ".git")
	var result strings.Builder
	for _, char := range base {
		if unicode.IsLetter(char) || unicode.IsDigit(char) || char == '_' {
			result.WriteRune(char)
		} else {
			result.WriteByte('_')
		}
	}
	if result.Len() == 0 || !isIdentifierStart(result.String()[0]) {
		return "native_" + result.String()
	}
	return result.String()
}

func parseLocalBinding(prefix string) (indent, name string, ok bool) {
	indentEnd := 0
	for indentEnd < len(prefix) && (prefix[indentEnd] == ' ' || prefix[indentEnd] == '\t') {
		indentEnd++
	}
	indent = prefix[:indentEnd]
	rest := prefix[indentEnd:]
	if !strings.HasPrefix(rest, "local") || (len(rest) > len("local") && isIdentifierPart(rest[len("local")])) {
		return "", "", false
	}
	cursor := skipSpace(rest, len("local"))
	name, cursor, ok = parseIdentifier(rest, cursor)
	if !ok {
		return "", "", false
	}
	cursor = skipSpace(rest, cursor)
	if cursor >= len(rest) || rest[cursor] != '=' || strings.TrimSpace(rest[cursor+1:]) != "" {
		return "", "", false
	}
	return indent, name, true
}

func findLocalTable(source, name string) (string, bool) {
	var found string
	for index := 0; index < len(source); {
		switch {
		case source[index] == '-' && index+1 < len(source) && source[index+1] == '-':
			index = skipComment(source, index)
			continue
		case source[index] == '"' || source[index] == '\'':
			next, err := skipQuoted(source, index)
			if err != nil {
				return "", false
			}
			index = next
			continue
		case source[index] == '[':
			if next, ok := skipLongString(source, index); ok {
				index = next
				continue
			}
		}
		if isIdentifierStart(source[index]) && hasWord(source, index, "local") &&
			(index == 0 || !isIdentifierPart(source[index-1])) {
			cursor := skipSpace(source, index+len("local"))
			declaredName, next, ok := parseIdentifier(source, cursor)
			if ok && declaredName == name {
				cursor = skipSpace(source, next)
				if cursor < len(source) && source[cursor] == '=' {
					start := skipSpace(source, cursor+1)
					if start < len(source) && source[start] == '{' {
						end, err := matching(source, start, '{', '}')
						if err == nil {
							found = source[start:end]
							index = end
							continue
						}
					}
				}
			}
		}
		index++
	}
	return found, found != ""
}
