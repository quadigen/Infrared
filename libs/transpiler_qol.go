package libs

import (
	"fmt"
	"strings"
)

func transformNullCoalescing(source string) (string, error) {
	var output strings.Builder
	output.Grow(len(source) + 32)
	cursor := 0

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
				return "", err
			}
			i = end
			continue
		}

		if source[i] != '?' || i+1 >= len(source) || source[i+1] != '?' {
			i++
			continue
		}
		if i+2 < len(source) && source[i+2] == '=' ||
			i > 0 && source[i-1] == '?' {
			return "", fmt.Errorf("malformed null-coalescing operator at byte %d", i)
		}

		leftStart, err := findNullCoalescingLeft(source, i)
		if err != nil {
			return "", err
		}
		rightEnd, err := findNullCoalescingRight(source, i+2)
		if err != nil {
			return "", err
		}
		left := strings.TrimSpace(source[leftStart:i])
		right := strings.TrimSpace(source[i+2 : rightEnd])
		if left == "" || right == "" {
			return "", fmt.Errorf("null-coalescing operator at byte %d requires a value on both sides", i)
		}

		left, err = transformNullCoalescing(left)
		if err != nil {
			return "", err
		}
		right, err = transformNullCoalescing(right)
		if err != nil {
			return "", err
		}

		if leftStart < cursor {
			return "", fmt.Errorf("overlapping null-coalescing expressions near byte %d", i)
		}
		output.WriteString(source[cursor:leftStart])
		output.WriteString("(function(__infrared_coalesce_value) ")
		output.WriteString("if __infrared_coalesce_value == nil then return (")
		output.WriteString(right)
		output.WriteString(") end return __infrared_coalesce_value end)(")
		output.WriteString(left)
		output.WriteByte(')')

		cursor = rightEnd
		i = rightEnd
	}
	output.WriteString(source[cursor:])
	return output.String(), nil
}

func findNullCoalescingLeft(source string, operator int) (int, error) {
	for i := operator - 1; i >= 0; {
		value := source[i]
		switch value {
		case ' ', '\t':
			i--
			continue
		case '\r', '\n':
			return i + 1, nil
		case ')', ']', '}':
			open, err := findMatchingOpenBackward(source, i, value)
			if err != nil {
				return 0, err
			}
			i = open - 1
			continue
		case '"', '\'':
			open, err := findQuoteOpenBackward(source, i, value)
			if err != nil {
				return 0, err
			}
			i = open - 1
			continue
		case '(', '[', '{', ',', ';':
			return i + 1, nil
		case '=':
			// Keep equality and comparison operators inside the left operand.
			if i > 0 && strings.ContainsRune("=!<>", rune(source[i-1])) ||
				i+1 < operator && source[i+1] == '=' {
				i--
				continue
			}
			return i + 1, nil
		}

		if isIdentifierPart(value) {
			end := i + 1
			for i >= 0 && isIdentifierPart(source[i]) {
				i--
			}
			word := source[i+1 : end]
			switch word {
			case "return", "then", "do", "local", "if", "elseif", "while", "until", "or", "and":
				return end, nil
			}
			continue
		}
		i--
	}
	return 0, nil
}

func findNullCoalescingRight(source string, start int) (int, error) {
	i := start
	for i < len(source) && (source[i] == ' ' || source[i] == '\t' || source[i] == '\r' || source[i] == '\n') {
		i++
	}
	expressionStart := i
	depthParen, depthBracket, depthBrace := 0, 0, 0

	for i < len(source) {
		switch {
		case source[i] == '-' && i+1 < len(source) && source[i+1] == '-':
			if depthParen == 0 && depthBracket == 0 && depthBrace == 0 {
				return i, nil
			}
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
				return 0, err
			}
			i = end
			continue
		}

		switch source[i] {
		case '(':
			depthParen++
		case ')':
			if depthParen == 0 && depthBracket == 0 && depthBrace == 0 {
				return i, nil
			}
			depthParen--
		case '[':
			depthBracket++
		case ']':
			if depthParen == 0 && depthBracket == 0 && depthBrace == 0 {
				return i, nil
			}
			depthBracket--
		case '{':
			depthBrace++
		case '}':
			if depthParen == 0 && depthBracket == 0 && depthBrace == 0 {
				return i, nil
			}
			depthBrace--
		case ',', ';', '\n', '\r':
			if depthParen == 0 && depthBracket == 0 && depthBrace == 0 {
				return i, nil
			}
		}

		if depthParen == 0 && depthBracket == 0 && depthBrace == 0 {
			switch source[i] {
			case '=':
				if i+1 < len(source) && source[i+1] == '=' {
					return i, nil
				}
			case '~':
				if i+1 < len(source) && source[i+1] == '=' {
					return i, nil
				}
			case '<', '>':
				return i, nil
			}
			if isIdentifierStart(source[i]) {
				end := i + 1
				for end < len(source) && isIdentifierPart(source[end]) {
					end++
				}
				switch source[i:end] {
				case "then", "do", "else", "elseif", "end", "until", "and", "or":
					return i, nil
				}
				i = end
				continue
			}
		}
		i++
	}

	if expressionStart >= len(source) {
		return expressionStart, nil
	}
	return len(source), nil
}

func findMatchingOpenBackward(source string, closeIndex int, close byte) (int, error) {
	open := byte('(')
	if close == ']' {
		open = '['
	} else if close == '}' {
		open = '{'
	}
	depth := 1
	for i := closeIndex - 1; i >= 0; i-- {
		if source[i] == '"' || source[i] == '\'' {
			start, err := findQuoteOpenBackward(source, i, source[i])
			if err != nil {
				return 0, err
			}
			i = start
			continue
		}
		if source[i] == close {
			depth++
		} else if source[i] == open {
			depth--
			if depth == 0 {
				return i, nil
			}
		}
	}
	return 0, fmt.Errorf("unmatched %q before null-coalescing operator", close)
}

func findQuoteOpenBackward(source string, closeIndex int, quote byte) (int, error) {
	for i := closeIndex - 1; i >= 0; i-- {
		if source[i] == quote && !isEscapedSourceByte(source, i) {
			return i, nil
		}
	}
	return 0, fmt.Errorf("unterminated quoted string before null-coalescing operator")
}

func isEscapedSourceByte(source string, index int) bool {
	backslashes := 0
	for i := index - 1; i >= 0 && source[i] == '\\'; i-- {
		backslashes++
	}
	return backslashes%2 == 1
}

// parseInterpolatedString parses $"..." and $'...' strings. Doubled braces
// escape a brace; single braces contain a Luau expression.
func parseInterpolatedString(source string, start int, knownStructs map[string]bool, generatedTypeSource string) (string, int, bool, error) {
	if start+1 >= len(source) || source[start] != '$' ||
		(source[start+1] != '"' && source[start+1] != '\'') {
		return "", start, false, nil
	}

	quote := source[start+1]
	var literal strings.Builder
	var parts []string
	i := start + 2

	flushLiteral := func() {
		if literal.Len() == 0 {
			return
		}
		parts = append(parts, string(quote)+literal.String()+string(quote))
		literal.Reset()
	}

	for i < len(source) {
		value := source[i]
		if value == '\\' {
			if i+1 >= len(source) {
				return "", start, true, fmt.Errorf("interpolated string at byte %d ends with an escape", start)
			}
			literal.WriteByte(value)
			literal.WriteByte(source[i+1])
			i += 2
			continue
		}
		if value == quote {
			i++
			if len(parts) == 0 {
				return string(quote) + literal.String() + string(quote), i, true, nil
			}
			flushLiteral()
			return "(" + strings.Join(parts, " .. ") + ")", i, true, nil
		}
		if value == '{' && i+1 < len(source) && source[i+1] == '{' {
			literal.WriteByte('{')
			i += 2
			continue
		}
		if value == '}' && i+1 < len(source) && source[i+1] == '}' {
			literal.WriteByte('}')
			i += 2
			continue
		}
		if value == '}' {
			return "", start, true, fmt.Errorf("unmatched '}' in interpolated string at byte %d", i)
		}
		if value != '{' {
			literal.WriteByte(value)
			i++
			continue
		}

		bodyEnd, end, err := findMatchingBrace(source, i)
		if err != nil {
			return "", start, true, fmt.Errorf("interpolated string at byte %d: %w", start, err)
		}
		expression := strings.TrimSpace(source[i+1 : bodyEnd])
		if expression == "" {
			return "", start, true, fmt.Errorf("empty interpolation at byte %d", i)
		}
		flushLiteral()
		expression, err = transformNullCoalescing(expression)
		if err != nil {
			return "", start, true, err
		}
		expression, err = transpileSourceBody(expression, knownStructs, generatedTypeSource, nil)
		if err != nil {
			return "", start, true, err
		}
		parts = append(parts, "tostring("+expression+")")
		i = end
	}

	return "", start, true, fmt.Errorf("unterminated interpolated string at byte %d", start)
}
