package libs

import (
	"fmt"
	"math/big"
	"strings"
)

type transpilerEnumExpressionParser struct {
	source string
	index  int
	values map[string]*big.Int
}

func evaluateTranspilerEnumExpression(source string, values map[string]*big.Int) (*big.Int, error) {
	parser := transpilerEnumExpressionParser{source: source, values: values}
	result, err := parser.parseBitwiseOr()
	if err != nil {
		return nil, err
	}
	parser.skipWhitespace()
	if parser.index != len(parser.source) {
		return nil, fmt.Errorf("unexpected token %q", parser.source[parser.index:])
	}
	return result, nil
}

func (p *transpilerEnumExpressionParser) parseBitwiseOr() (*big.Int, error) {
	left, err := p.parseBitwiseXor()
	if err != nil {
		return nil, err
	}
	for p.consume("|") {
		right, parseErr := p.parseBitwiseXor()
		if parseErr != nil {
			return nil, parseErr
		}
		left = new(big.Int).Or(left, right)
	}
	return left, nil
}

func (p *transpilerEnumExpressionParser) parseBitwiseXor() (*big.Int, error) {
	left, err := p.parseBitwiseAnd()
	if err != nil {
		return nil, err
	}
	for p.consume("^") {
		right, parseErr := p.parseBitwiseAnd()
		if parseErr != nil {
			return nil, parseErr
		}
		left = new(big.Int).Xor(left, right)
	}
	return left, nil
}

func (p *transpilerEnumExpressionParser) parseBitwiseAnd() (*big.Int, error) {
	left, err := p.parseShift()
	if err != nil {
		return nil, err
	}
	for p.consume("&") {
		right, parseErr := p.parseShift()
		if parseErr != nil {
			return nil, parseErr
		}
		left = new(big.Int).And(left, right)
	}
	return left, nil
}

func (p *transpilerEnumExpressionParser) parseShift() (*big.Int, error) {
	left, err := p.parseAdditive()
	if err != nil {
		return nil, err
	}
	for {
		operator := ""
		if p.consume("<<") {
			operator = "<<"
		} else if p.consume(">>") {
			operator = ">>"
		} else {
			break
		}

		right, parseErr := p.parseAdditive()
		if parseErr != nil {
			return nil, parseErr
		}
		if right.Sign() < 0 || !right.IsUint64() || right.Uint64() > 31 {
			return nil, fmt.Errorf("shift count must be between 0 and 31 for a 32-bit enum value")
		}
		if operator == "<<" {
			left = new(big.Int).Lsh(left, uint(right.Uint64()))
		} else {
			left = new(big.Int).Rsh(left, uint(right.Uint64()))
		}
	}
	return left, nil
}

func (p *transpilerEnumExpressionParser) parseAdditive() (*big.Int, error) {
	left, err := p.parseMultiplicative()
	if err != nil {
		return nil, err
	}
	for {
		operator := ""
		if p.consume("+") {
			operator = "+"
		} else if p.consume("-") {
			operator = "-"
		} else {
			break
		}

		right, parseErr := p.parseMultiplicative()
		if parseErr != nil {
			return nil, parseErr
		}
		if operator == "+" {
			left = new(big.Int).Add(left, right)
		} else {
			left = new(big.Int).Sub(left, right)
		}
	}
	return left, nil
}

func (p *transpilerEnumExpressionParser) parseMultiplicative() (*big.Int, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for {
		operator := ""
		if p.consume("*") {
			operator = "*"
		} else if p.consume("/") {
			operator = "/"
		} else if p.consume("%") {
			operator = "%"
		} else {
			break
		}

		right, parseErr := p.parseUnary()
		if parseErr != nil {
			return nil, parseErr
		}
		if (operator == "/" || operator == "%") && right.Sign() == 0 {
			return nil, fmt.Errorf("division by zero in enum initializer")
		}
		switch operator {
		case "*":
			left = new(big.Int).Mul(left, right)
		case "/":
			left = new(big.Int).Quo(left, right)
		case "%":
			left = new(big.Int).Rem(left, right)
		}
	}
	return left, nil
}

func (p *transpilerEnumExpressionParser) parseUnary() (*big.Int, error) {
	if p.consume("+") {
		return p.parseUnary()
	}
	if p.consume("-") {
		value, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return new(big.Int).Neg(value), nil
	}
	if p.consume("~") {
		value, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return complementTranspilerEnumValue(value), nil
	}
	return p.parsePrimary()
}

func (p *transpilerEnumExpressionParser) parsePrimary() (*big.Int, error) {
	p.skipWhitespace()
	if p.index >= len(p.source) {
		return nil, fmt.Errorf("expected an integer, enum member, or parenthesized expression")
	}

	if p.source[p.index] == '(' {
		p.index++
		value, err := p.parseBitwiseOr()
		if err != nil {
			return nil, err
		}
		if !p.consume(")") {
			return nil, fmt.Errorf("expected ')' in enum initializer")
		}
		return value, nil
	}

	if p.source[p.index] >= '0' && p.source[p.index] <= '9' {
		start := p.index
		for p.index < len(p.source) && isIdentifierPart(p.source[p.index]) {
			p.index++
		}
		literal := p.source[start:p.index]
		base := 10
		if strings.HasPrefix(literal, "0x") || strings.HasPrefix(literal, "0X") ||
			strings.HasPrefix(literal, "0b") || strings.HasPrefix(literal, "0B") {
			base = 0
		}
		value, ok := new(big.Int).SetString(literal, base)
		if !ok {
			return nil, fmt.Errorf("invalid integer literal %q", literal)
		}
		return value, nil
	}

	if isIdentifierStart(p.source[p.index]) {
		start := p.index
		p.index++
		for p.index < len(p.source) && isIdentifierPart(p.source[p.index]) {
			p.index++
		}
		name := p.source[start:p.index]
		value, exists := p.values[name]
		if !exists {
			return nil, fmt.Errorf("enum member %q has not been declared earlier", name)
		}
		return new(big.Int).Set(value), nil
	}

	return nil, fmt.Errorf("unexpected character %q in enum initializer", p.source[p.index])
}

func (p *transpilerEnumExpressionParser) consume(token string) bool {
	p.skipWhitespace()
	if !strings.HasPrefix(p.source[p.index:], token) {
		return false
	}
	p.index += len(token)
	return true
}

func (p *transpilerEnumExpressionParser) skipWhitespace() {
	for p.index < len(p.source) {
		switch p.source[p.index] {
		case ' ', '\t', '\r', '\n':
			p.index++
		default:
			return
		}
	}
}

func complementTranspilerEnumValue(value *big.Int) *big.Int {
	mask := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 32), big.NewInt(1))
	result := new(big.Int).Xor(new(big.Int).And(new(big.Int).Set(value), mask), mask)
	if result.Bit(31) != 0 {
		result.Sub(result, new(big.Int).Lsh(big.NewInt(1), 32))
	}
	return result
}
