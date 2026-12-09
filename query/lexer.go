package query

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type tokenKind int

const (
	tkEOF tokenKind = iota
	tkLParen
	tkRParen
	tkAnd
	tkOr
	tkField
	tkBare
)

type token struct {
	kind tokenKind
	expr Expr // set for tkField and tkBare
	pos  Pos
}

// tokenize splits the query into tokens. Whitespace separates tokens;
// parentheses are their own tokens and terminate bare words; a word spelled
// AND or OR (case-insensitive) becomes an operator token; anything else is a
// bare-text token, which includes unknown "field=value" shapes — an
// unrecognized field name is full-text search material, not an error, the
// same fallback the reference uses.
//
// Unlike the reference tokenizer, whitespace is tested on decoded runes, so
// a multi-byte character whose last byte happens to be 0x85 or 0xA0 can no
// longer split a bare word in half.
func tokenize(s string) []token {
	var tokens []token
	i := 0
	for i < len(s) {
		for i < len(s) {
			r, w := utf8.DecodeRuneInString(s[i:])
			if !unicode.IsSpace(r) {
				break
			}
			i += w
		}
		if i >= len(s) {
			break
		}
		switch s[i] {
		case '(':
			tokens = append(tokens, token{kind: tkLParen, pos: posAt(s, i)})
			i++
		case ')':
			tokens = append(tokens, token{kind: tkRParen, pos: posAt(s, i)})
			i++
		default:
			if expr, end, ok := tryParseFieldExpr(s, i); ok {
				tokens = append(tokens, token{kind: tkField, expr: expr, pos: posAt(s, i)})
				i = end
				continue
			}
			word, end := readToken(s, i)
			if word == "" {
				i++
				continue
			}
			switch strings.ToUpper(word) {
			case "AND":
				tokens = append(tokens, token{kind: tkAnd, pos: posAt(s, i)})
			case "OR":
				tokens = append(tokens, token{kind: tkOr, pos: posAt(s, i)})
			default:
				tokens = append(tokens, token{
					kind: tkBare,
					expr: Expr{Field: "", Op: "=", Value: word},
					pos:  posAt(s, i),
				})
			}
			i = end
		}
	}
	tokens = append(tokens, token{kind: tkEOF, pos: posAt(s, len(s))})
	return tokens
}

// tryParseFieldExpr tries to read "field op value" at pos. It only succeeds
// for known field names — an unknown name must fall through to bare text.
func tryParseFieldExpr(s string, pos int) (Expr, int, bool) {
	i := pos
	if i >= len(s) || !isIdentStart(s[i]) {
		return Expr{}, pos, false
	}
	for i < len(s) && isIdentChar(s[i]) {
		i++
	}
	field := strings.ToLower(s[pos:i])
	if _, known := fieldKinds[field]; !known {
		return Expr{}, pos, false
	}
	if i >= len(s) {
		return Expr{}, pos, false
	}
	var op string
	switch {
	case i+1 < len(s) && (s[i] == '=' || s[i] == '!' || s[i] == '>' || s[i] == '<') && s[i+1] == '=':
		op = s[i : i+2]
		i += 2
	case s[i] == '>' || s[i] == '<' || s[i] == '=':
		op = string(s[i])
		i++
	default:
		return Expr{}, pos, false
	}
	value, end := readToken(s, i)
	if end == i {
		return Expr{}, pos, false
	}
	return Expr{Field: field, Op: op, Value: value}, end, true
}

// readToken reads one value token starting at pos: a double-quoted literal
// (which may contain spaces and parentheses but has no escape syntax), or an
// unquoted word up to whitespace or a parenthesis.
func readToken(s string, pos int) (string, int) {
	if pos >= len(s) {
		return "", pos
	}
	if s[pos] == '"' {
		i := pos + 1
		for i < len(s) && s[i] != '"' {
			i++
		}
		val := s[pos+1 : i]
		if i < len(s) {
			i++ // consume the closing quote when present
		}
		return val, i
	}
	i := pos
	for i < len(s) {
		r, w := utf8.DecodeRuneInString(s[i:])
		if unicode.IsSpace(r) || s[i] == '(' || s[i] == ')' {
			break
		}
		i += w
	}
	return s[pos:i], i
}

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isIdentChar(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

// posAt converts a byte offset into a Pos with 1-based line and rune column.
// Queries are short, so rescanning the prefix per token is fine.
func posAt(s string, offset int) Pos {
	line, col := 1, 1
	for i := 0; i < offset && i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		if r == '\n' {
			line++
			col = 1
		} else {
			col++
		}
		i += w
	}
	return Pos{Offset: offset, Line: line, Col: col}
}
