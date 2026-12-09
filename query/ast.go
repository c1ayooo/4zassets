package query

// Expr is one leaf clause: field op value. An empty Field marks a bare-text
// token meant for full-text search across the main text fields; its Op is
// always "=".
type Expr struct {
	Field string
	Op    string // "=", "==", "!=", ">", ">=", "<", "<="
	Value string
}

// Pos locates a node in the source query: byte offset plus 1-based line and
// rune column, so error messages can point at the offending token.
type Pos struct {
	Offset int
	Line   int
	Col    int
}

// Node is one node of the syntax tree. The set of implementations is closed:
// And, Or and Leaf are the only ones, produced exclusively by Parse.
type Node interface {
	node()
}

// And is a conjunction of child nodes.
type And struct {
	Children []Node
}

// Or is a disjunction of child nodes.
type Or struct {
	Children []Node
}

// Leaf is a single clause with its source position.
type Leaf struct {
	Expr Expr
	Pos  Pos
}

func (*And) node()  {}
func (*Or) node()   {}
func (*Leaf) node() {}

// Walk visits the tree depth-first in pre-order. f runs for every node; when
// it returns false the walk does not descend into that node's children (a
// leaf has none, so returning false only skips further visits under it).
// A nil node is a no-op, which is how callers handle a blank query.
func Walk(n Node, f func(Node) bool) {
	if n == nil {
		return
	}
	if !f(n) {
		return
	}
	var children []Node
	switch t := n.(type) {
	case *And:
		children = t.Children
	case *Or:
		children = t.Children
	}
	for _, c := range children {
		Walk(c, f)
	}
}
