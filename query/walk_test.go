package query

import "testing"

// collectNodes walks the tree and appends the nodes in visit order.
func collectNodes(n Node, f func(Node) bool) []Node {
	var out []Node
	Walk(n, func(node Node) bool {
		if f(node) {
			out = append(out, node)
		}
		return true
	})
	return out
}

// TestWalkVisitsPreOrder pins the traversal contract: depth-first pre-order,
// parent before children, children in source order.
func TestWalkVisitsPreOrder(t *testing.T) {
	n, err := Parse("(a OR b) AND c")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	var kinds []string
	for _, node := range collectNodes(n, func(Node) bool { return true }) {
		switch node.(type) {
		case *And:
			kinds = append(kinds, "and")
		case *Or:
			kinds = append(kinds, "or")
		case *Leaf:
			kinds = append(kinds, "leaf")
		}
	}
	want := []string{"and", "or", "leaf", "leaf", "leaf"}
	if len(kinds) != len(want) {
		t.Fatalf("visit order = %v, want %v", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("visit order = %v, want %v", kinds, want)
		}
	}
}

// TestWalkLeaves pins the leaf-collecting pattern the store will use: the
// visitor sees every clause exactly once, in source order.
func TestWalkLeaves(t *testing.T) {
	n, err := Parse("domain=a AND port>80 OR b")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	var values []string
	for _, node := range collectNodes(n, func(Node) bool { return true }) {
		if leaf, ok := node.(*Leaf); ok {
			values = append(values, leaf.Expr.Value)
		}
	}
	want := []string{"a", "80", "b"}
	if len(values) != len(want) {
		t.Fatalf("leaves = %v, want %v", values, want)
	}
	for i := range want {
		if values[i] != want[i] {
			t.Fatalf("leaves = %v, want %v", values, want)
		}
	}
}

// TestWalkCanSkipSubtrees pins that returning false stops descent: skipping
// the Or node skips its leaves but not the following sibling.
func TestWalkCanSkipSubtrees(t *testing.T) {
	n, err := Parse("(a OR b) AND c")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	var seen []string
	Walk(n, func(node Node) bool {
		switch t := node.(type) {
		case *Or:
			return false
		case *Leaf:
			seen = append(seen, t.Expr.Value)
		}
		return true
	})
	if len(seen) != 1 || seen[0] != "c" {
		t.Fatalf("seen = %v, want [c]", seen)
	}
}

// TestWalkNilIsNoop pins that a nil tree — the blank-query result — walks to
// nothing instead of panicking.
func TestWalkNilIsNoop(t *testing.T) {
	called := false
	Walk(nil, func(Node) bool { called = true; return true })
	if called {
		t.Fatalf("Walk(nil) invoked the visitor")
	}
}
