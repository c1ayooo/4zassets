package query

import "fmt"

type parser struct {
	source string
	tokens []token
	pos    int
}

func (p *parser) peek() token {
	if p.pos >= len(p.tokens) {
		return token{kind: tkEOF, pos: posAt(p.source, len(p.source))}
	}
	return p.tokens[p.pos]
}

func (p *parser) consume() token {
	t := p.peek()
	p.pos++
	return t
}

// errorf builds an error with the position of the offending token, so the
// caller sees where the query went wrong instead of just that it did.
func (p *parser) errorf(pos Pos, format string, args ...any) error {
	return wrapQueryError(ErrInvalidQuery, fmt.Sprintf("查询语法错误（%d:%d）：%s", pos.Line, pos.Col, fmt.Sprintf(format, args...)))
}

func (p *parser) parseOr() (Node, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	children := []Node{left}
	for p.peek().kind == tkOr {
		p.consume()
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		children = append(children, right)
	}
	if len(children) == 1 {
		return children[0], nil
	}
	return &Or{Children: children}, nil
}

func (p *parser) parseAnd() (Node, error) {
	left, err := p.parseAtom()
	if err != nil {
		return nil, err
	}
	children := []Node{left}
	for p.peek().kind == tkAnd {
		p.consume()
		right, err := p.parseAtom()
		if err != nil {
			return nil, err
		}
		children = append(children, right)
	}
	if len(children) == 1 {
		return children[0], nil
	}
	return &And{Children: children}, nil
}

func (p *parser) parseAtom() (Node, error) {
	t := p.peek()
	switch t.kind {
	case tkField, tkBare:
		p.consume()
		return &Leaf{Expr: t.expr, Pos: t.pos}, nil
	case tkLParen:
		p.consume()
		node, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		if p.peek().kind != tkRParen {
			return nil, p.errorf(p.peek().pos, "缺少右括号 ')'")
		}
		p.consume()
		return node, nil
	case tkEOF:
		return nil, p.errorf(t.pos, "表达式不完整")
	default:
		return nil, p.errorf(t.pos, "意外的符号 %s", describeToken(t))
	}
}

// describeToken renders a token for error messages.
func describeToken(t token) string {
	switch t.kind {
	case tkEOF:
		return "查询结束"
	case tkLParen:
		return "'('"
	case tkRParen:
		return "')'"
	case tkAnd:
		return "'AND'"
	case tkOr:
		return "'OR'"
	case tkField:
		return fmt.Sprintf("条件 '%s%s%s'", t.expr.Field, t.expr.Op, t.expr.Value)
	default:
		return fmt.Sprintf("词条 '%s'", t.expr.Value)
	}
}
