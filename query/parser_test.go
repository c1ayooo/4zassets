package query

import (
	"reflect"
	"strings"
	"testing"
)

// leafOf asserts the tree is a single leaf and returns it.
func leafOf(t *testing.T, n Node) Leaf {
	t.Helper()
	leaf, ok := n.(*Leaf)
	if !ok {
		t.Fatalf("tree = %T, want *Leaf", n)
	}
	return *leaf
}

// TestParseBlankQueryReturnsNilTree pins the blank-query contract: no input
// means no filter, and both Parse and Validate accept it.
func TestParseBlankQueryReturnsNilTree(t *testing.T) {
	for _, s := range []string{"", "   ", "\n\t"} {
		n, err := Parse(s)
		if err != nil {
			t.Fatalf("Parse(%q): %v", s, err)
		}
		if n != nil {
			t.Fatalf("Parse(%q) = %v, want nil tree", s, n)
		}
		if err := Validate(s); err != nil {
			t.Fatalf("Validate(%q) = %v, want nil", s, err)
		}
	}
}

// TestParseFieldClause pins the clause shapes: every comparison operator the
// lexer can emit, field names folded to lowercase, and the position pointing
// at the start of the clause.
func TestParseFieldClause(t *testing.T) {
	tests := []struct {
		query string
		field string
		op    string
		value string
	}{
		{"domain=example.com", "domain", "=", "example.com"},
		{"domain==example.com", "domain", "==", "example.com"},
		{"domain!=example.com", "domain", "!=", "example.com"},
		{"port>8080", "port", ">", "8080"},
		{"port>=8080", "port", ">=", "8080"},
		{"port<8080", "port", "<", "8080"},
		{"port<=8080", "port", "<=", "8080"},
		{"PORT==8080", "port", "==", "8080"},
	}
	for _, tc := range tests {
		n, err := Parse(tc.query)
		if err != nil {
			t.Fatalf("Parse(%q): %v", tc.query, err)
		}
		leaf := leafOf(t, n)
		if leaf.Expr.Field != tc.field || leaf.Expr.Op != tc.op || leaf.Expr.Value != tc.value {
			t.Errorf("Parse(%q) = %+v, want %s %s %s", tc.query, leaf.Expr, tc.field, tc.op, tc.value)
		}
		if leaf.Pos.Line != 1 || leaf.Pos.Col != 1 {
			t.Errorf("Parse(%q).Pos = %d:%d, want 1:1", tc.query, leaf.Pos.Line, leaf.Pos.Col)
		}
	}
}

// TestParseBareWord pins the bare-text clause: empty field, "=" operator,
// the word as value.
func TestParseBareWord(t *testing.T) {
	n, err := Parse("example")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	leaf := leafOf(t, n)
	if leaf.Expr.Field != "" || leaf.Expr.Op != "=" || leaf.Expr.Value != "example" {
		t.Errorf("bare word = %+v, want {\"\" \"=\" example}", leaf.Expr)
	}
}

// TestUnknownFieldFallsBackToBareText pins the fallback: an unknown field
// name never errors at parse time, the whole "name=value" shape becomes a
// full-text token; a known field with no value stays bare text too; a field
// removed from the catalog is now an unknown name and falls back the same
// way.
func TestUnknownFieldFallsBackToBareText(t *testing.T) {
	tests := []struct{ query, wantValue string }{
		{"foo=bar", "foo=bar"},
		{"colour=web", "colour=web"},
		{"page_title=hello", "page_title=hello"},
		{"task_id=12", "task_id=12"},
		{"domain=", "domain="},
	}
	for _, tc := range tests {
		n, err := Parse(tc.query)
		if err != nil {
			t.Fatalf("Parse(%q): %v", tc.query, err)
		}
		if leaf := leafOf(t, n); leaf.Expr.Field != "" || leaf.Expr.Value != tc.wantValue {
			t.Errorf("Parse(%q) = %+v, want bare %q", tc.query, leaf.Expr, tc.wantValue)
		}
	}
}

// TestQuotedLiteral pins quoting: spaces and parentheses survive inside
// double quotes, and an unterminated quote reads to the end of the query
// instead of erroring — the reference behavior, kept and documented as a
// limitation (no escape syntax exists).
func TestQuotedLiteral(t *testing.T) {
	n, err := Parse(`url="hello (world)"`)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if leaf := leafOf(t, n); leaf.Expr.Value != "hello (world)" {
		t.Errorf("quoted value = %q", leaf.Expr.Value)
	}
	n, err = Parse(`url="abc`)
	if err != nil {
		t.Fatalf("Parse unterminated: %v", err)
	}
	if leaf := leafOf(t, n); leaf.Expr.Value != "abc" {
		t.Errorf("unterminated value = %q, want abc", leaf.Expr.Value)
	}
}

// TestAndBindsTighterThanOr pins precedence: "a AND b OR c" is
// Or(And(a,b), c), and symmetrically for the other order.
func TestAndBindsTighterThanOr(t *testing.T) {
	n, err := Parse("a AND b OR c")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	or, ok := n.(*Or)
	if !ok || len(or.Children) != 2 {
		t.Fatalf("tree = %#v, want Or with 2 children", n)
	}
	and, ok := or.Children[0].(*And)
	if !ok || len(and.Children) != 2 {
		t.Fatalf("left child = %#v, want And with 2 children", or.Children[0])
	}
	if leafOf(t, or.Children[1]).Expr.Value != "c" {
		t.Errorf("right child = %v", or.Children[1])
	}

	n, err = Parse("a OR b AND c")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	or, ok = n.(*Or)
	if !ok || len(or.Children) != 2 {
		t.Fatalf("tree = %#v, want Or with 2 children", n)
	}
	if leafOf(t, or.Children[0]).Expr.Value != "a" {
		t.Errorf("left child = %v", or.Children[0])
	}
	if _, ok := or.Children[1].(*And); !ok {
		t.Errorf("right child = %T, want *And", or.Children[1])
	}
}

// TestParensOverridePrecedence pins grouping: parentheses lift the inner OR
// above the outer AND.
func TestParensOverridePrecedence(t *testing.T) {
	n, err := Parse("(a OR b) AND c")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	and, ok := n.(*And)
	if !ok || len(and.Children) != 2 {
		t.Fatalf("tree = %#v, want And with 2 children", n)
	}
	or, ok := and.Children[0].(*Or)
	if !ok || len(or.Children) != 2 {
		t.Fatalf("grouped child = %#v, want Or with 2 children", and.Children[0])
	}
	if leafOf(t, and.Children[1]).Expr.Value != "c" {
		t.Errorf("right child = %v", and.Children[1])
	}
}

// TestNaryOperatorsCollapse pins that a chain of the same operator becomes
// one n-ary node, not nested pairs.
func TestNaryOperatorsCollapse(t *testing.T) {
	n, err := Parse("a OR b OR c")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if or, ok := n.(*Or); !ok || len(or.Children) != 3 {
		t.Fatalf("tree = %#v, want Or with 3 children", n)
	}
	n, err = Parse("a AND b AND c AND d")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if and, ok := n.(*And); !ok || len(and.Children) != 4 {
		t.Fatalf("tree = %#v, want And with 4 children", n)
	}
}

// TestCaseInsensitiveOperators pins that and/or/And/OR all act as operators.
func TestCaseInsensitiveOperators(t *testing.T) {
	for _, q := range []string{"a and b", "a AND b", "a And b"} {
		n, err := Parse(q)
		if err != nil {
			t.Fatalf("Parse(%q): %v", q, err)
		}
		if _, ok := n.(*And); !ok {
			t.Errorf("Parse(%q) = %T, want *And", q, n)
		}
	}
	n, err := Parse("a oR b")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if _, ok := n.(*Or); !ok {
		t.Errorf("Parse = %T, want *Or", n)
	}
}

// TestUnicodeBareWordsStayWhole pins rune-safe tokenization: a multi-byte
// word survives as one token even when its UTF-8 bytes contain values that
// look like ASCII control whitespace when misread byte-wise (the reference
// tokenizer had that bug; adjacency of two words is an error here, so the
// single-word parse is the observable).
func TestUnicodeBareWordsStayWhole(t *testing.T) {
	n, err := Parse("页面标题")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if leaf := leafOf(t, n); leaf.Expr.Value != "页面标题" {
		t.Fatalf("bare word = %q, want intact 页面标题", leaf.Expr.Value)
	}
	if _, err := Parse("页面 標題"); err == nil {
		t.Fatalf("adjacent bare words: want error (no implicit AND)")
	}
}

// TestParseErrorsCarryPosition pins the error contract: every parse error
// says what is wrong and where, in line:column form.
func TestParseErrorsCarryPosition(t *testing.T) {
	tests := []struct {
		query    string
		contains []string
	}{
		{"(domain=a", []string{"缺少右括号", "1:10"}},
		{"a AND (b", []string{"缺少右括号", "1:9"}},
		{"domain=a b", []string{"意外的内容", "词条 'b'", "1:10"}},
		{"AND", []string{"意外的符号", "'AND'", "1:1"}},
		{"a AND", []string{"表达式不完整", "1:6"}},
		{"(a\nb AND (c", []string{"缺少右括号", "2:1"}},
	}
	for _, tc := range tests {
		n, err := Parse(tc.query)
		if err == nil {
			t.Fatalf("Parse(%q): want error, got tree %v", tc.query, n)
		}
		for _, want := range tc.contains {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("Parse(%q): error %q does not mention %q", tc.query, err, want)
			}
		}
	}
}

// TestLeafKeepsSourcePositionDoubleChecks the Pos fields beyond the message
// text: offset, line and column come from the source query.
func TestLeafKeepsSourcePosition(t *testing.T) {
	n, err := Parse("  domain=x")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	leaf := leafOf(t, n)
	want := Pos{Offset: 2, Line: 1, Col: 3}
	if !reflect.DeepEqual(leaf.Pos, want) {
		t.Errorf("Pos = %+v, want %+v", leaf.Pos, want)
	}
}
