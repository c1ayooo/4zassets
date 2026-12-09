package query

import (
	"fmt"
	"strconv"
	"strings"
)

// Validate parses the query and checks every clause without executing it:
// value parseability per field kind and operator applicability. HTTP callers
// use it to distinguish client syntax errors from query failures, which must
// remain server errors. A blank query is valid — it means "match everything".
func Validate(s string) error {
	n, err := Parse(s)
	if err != nil {
		return err
	}
	return ValidateNode(n)
}

// ValidateNode checks an already-parsed tree with the same rules as
// Validate, so an executor that parses once can keep the tree and still run
// the full clause checks.
func ValidateNode(n Node) error {
	var verr error
	Walk(n, func(node Node) bool {
		if verr != nil {
			return false
		}
		leaf, ok := node.(*Leaf)
		if !ok {
			return true
		}
		verr = validateLeaf(leaf)
		return verr == nil
	})
	return verr
}

// validateLeaf checks one clause against its field kind. Field names are
// known by construction (an unknown name never becomes a field token): an
// integer field needs an integer, an enum field needs an operator within
// {==, !=} and a value from its closed set, a string field must use the
// text operator family. The project field carries the shell's string ids and
// refuses an empty value: empty would silently mean "no filter" instead of a
// project.
func validateLeaf(l *Leaf) error {
	e := l.Expr
	if e.Field == "" {
		return nil // bare text needs no validation
	}
	if e.Field == "project" && strings.TrimSpace(e.Value) == "" {
		return l.errorf("字段 project 需要项目编号（如 p1），不能为空")
	}
	switch fieldKinds[e.Field] {
	case FieldNumeric:
		if _, err := strconv.Atoi(e.Value); err != nil {
			return l.errorf("字段 %s 需要整数值: %s", e.Field, e.Value)
		}
		if !isComparisonOp(e.Op) {
			return l.errorf("字段 %s 不支持运算符 %s", e.Field, e.Op)
		}
	case FieldEnum:
		if e.Op != "==" && e.Op != "!=" {
			return l.errorf("枚举字段 %s 只支持 == 与 !=（模糊匹配会把 tested 与 untested 混在一起），请写 %s==%s", e.Field, e.Field, e.Value)
		}
		values, ok := FieldValues(e.Field)
		if !ok {
			return l.errorf("字段 %s 没有定义取值集合", e.Field) // unreachable: enum fields always carry a set
		}
		for _, v := range values {
			if e.Value == v {
				return nil
			}
		}
		return l.errorf("枚举字段 %s 的取值是 %s，收到 %q", e.Field, strings.Join(values, "、"), e.Value)
	case FieldString:
		if e.Op != "=" && e.Op != "==" && e.Op != "!=" {
			return l.errorf("字符串字段 %s 不支持运算符 %s", e.Field, e.Op)
		}
	}
	return nil
}

func (l *Leaf) errorf(format string, args ...any) error {
	return wrapQueryError(ErrInvalidQuery, fmt.Sprintf("查询校验错误（%d:%d）：%s", l.Pos.Line, l.Pos.Col, fmt.Sprintf(format, args...)))
}

func isComparisonOp(op string) bool {
	switch op {
	case "=", "==", "!=", ">", ">=", "<", "<=":
		return true
	}
	return false
}
