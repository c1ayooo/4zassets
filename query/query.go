// Package query provides the asset query language: a typed syntax tree with
// a parser and validation, all pure functions. Parsing and validation live
// here; execution belongs to the store package, so nothing here generates
// SQL and callers never bypass the parser to write filters by hand.
//
// Grammar (AND binds tighter than OR, operators are case-insensitive):
//
//	expr     = or_expr
//	or_expr  = and_expr (OR and_expr)*
//	and_expr = atom    (AND atom)*
//	atom     = FIELD | BARE | '(' expr ')'
//	FIELD    = name ('=' | '==' | '!=' | '>' | '>=' | '<' | '<=') value
//	BARE     = word | '"quoted text"'
//
// Ported from ARTEX-Pro db/asset_dsl.go (parse and validate paths only; the
// SQL builder and store methods are intentionally not ported).
// Original author: Autumn-27. Original license: AGPL-3.0.
// This repository is distributed with 4zrcin under AGPL-3.0.
package query

import "strings"

// Parse parses a query string into its typed syntax tree. A blank query
// returns a nil tree meaning "match everything" — the executor treats it as
// no filter, the same way the reference does.
func Parse(s string) (Node, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	p := &parser{source: s, tokens: tokenize(s)}
	n, err := p.parseOr()
	if err != nil {
		return nil, err
	}
	if t := p.peek(); t.kind != tkEOF {
		return nil, p.errorf(t.pos, "意外的内容 %s", describeToken(t))
	}
	return n, nil
}
