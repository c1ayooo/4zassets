package store

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"github.com/c1ayooo/4zassets/query"
)

// SearchOptions carries the paging parameters: Limit <= 0 means the default
// page size, Cursor is the opaque token returned by the previous page.
type SearchOptions struct {
	Limit  int
	Cursor string
}

// SearchResult is one page plus the cursor for the next one; an empty
// NextCursor means the end.
type SearchResult struct {
	Items      []Asset
	NextCursor string
}

const defaultSearchLimit = 50

// fieldColumns maps every query field to the concrete column or attrs path
// the executor reads. A field without an entry here cannot be executed — the
// executor reports it as an error instead of treating it as a non-match.
var fieldColumns = map[string]string{
	"domain":       "json_extract(a.attrs,'$.domain')",
	"root_domain":  "json_extract(a.attrs,'$.root_domain')",
	"ip":           "json_extract(a.attrs,'$.ip')",
	"port":         "json_extract(a.attrs,'$.port')",
	"url":          "json_extract(a.attrs,'$.url')",
	"service_type": "json_extract(a.attrs,'$.service_type')",
	"method":       "json_extract(a.attrs,'$.method')",
	"path":         "json_extract(a.attrs,'$.path')",
	"app_name":     "json_extract(a.attrs,'$.app_name')",
	"bundle_id":    "json_extract(a.attrs,'$.bundle_id')",
	"record_type":  "json_extract(a.attrs,'$.record_type')",
}

// bareTextColumns are the columns a bare-text token searches.
var bareTextColumns = []string{
	"a.label",
	"json_extract(a.attrs,'$.domain')",
	"json_extract(a.attrs,'$.root_domain')",
	"json_extract(a.attrs,'$.url')",
	"json_extract(a.attrs,'$.ip')",
	"json_extract(a.attrs,'$.app_name')",
	"json_extract(a.attrs,'$.bundle_id')",
}

// Search parses and validates the expression, translates it into
// parameterized SQL over the assets table, and returns one page. A non-empty
// projectID (the shell's string id, p1, …) restricts the search to that
// project's membership; empty searches the whole library. The query field
// project always means an exact match on membership, whatever operator was
// written.
func (s *Store) Search(projectID string, expr string, opts SearchOptions) (SearchResult, error) {
	node, err := query.Parse(expr)
	if err != nil {
		return SearchResult{}, err
	}
	if err := query.ValidateNode(node); err != nil {
		return SearchResult{}, err
	}
	var exprArgs []any
	var exprSQL string
	if node != nil {
		exprSQL, err = translate(node, projectID, &exprArgs)
		if err != nil {
			return SearchResult{}, err
		}
	}
	where := "1=1"
	args := []any{}
	if projectID != "" {
		where = "EXISTS(SELECT 1 FROM members m WHERE m.asset_id=a.id AND m.project_id=?)"
		args = append(args, projectID)
		if exprSQL != "" {
			where += " AND (" + exprSQL + ")"
			args = append(args, exprArgs...)
		}
	} else if exprSQL != "" {
		where = exprSQL
		args = exprArgs
	}
	if opts.Cursor != "" {
		cursorID, err := decodeCursor(opts.Cursor)
		if err != nil {
			return SearchResult{}, err
		}
		where += " AND a.id > ?"
		args = append(args, cursorID)
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = defaultSearchLimit
	}
	args = append(args, limit)
	rows, err := s.db.Query("SELECT "+assetCols+" FROM assets a WHERE "+where+" ORDER BY a.id LIMIT ?", args...)
	if err != nil {
		return SearchResult{}, err
	}
	defer rows.Close()
	items, err := scanAssets(rows)
	if err != nil {
		return SearchResult{}, err
	}
	out := SearchResult{Items: items}
	if len(items) == limit {
		out.NextCursor = encodeCursor(items[len(items)-1].ID)
	}
	return out, nil
}

// translate walks the tree pre-order and builds the WHERE fragment, appending
// bind parameters in the same order the SQL placeholders appear.
func translate(n query.Node, projectID string, args *[]any) (string, error) {
	switch t := n.(type) {
	case *query.And:
		parts := make([]string, 0, len(t.Children))
		for _, c := range t.Children {
			sql, err := translate(c, projectID, args)
			if err != nil {
				return "", err
			}
			parts = append(parts, "("+sql+")")
		}
		return strings.Join(parts, " AND "), nil
	case *query.Or:
		parts := make([]string, 0, len(t.Children))
		for _, c := range t.Children {
			sql, err := translate(c, projectID, args)
			if err != nil {
				return "", err
			}
			parts = append(parts, "("+sql+")")
		}
		return strings.Join(parts, " OR "), nil
	case *query.Leaf:
		return leafSQL(t, projectID, args)
	}
	return "", fmt.Errorf("未知语法树节点 %T", n)
}

func leafSQL(l *query.Leaf, projectID string, args *[]any) (string, error) {
	e := l.Expr
	if e.Field == "" {
		pattern := "%" + e.Value + "%"
		parts := make([]string, 0, len(bareTextColumns))
		for _, col := range bareTextColumns {
			parts = append(parts, col+" LIKE ?")
			*args = append(*args, pattern)
		}
		return "(" + strings.Join(parts, " OR ") + ")", nil
	}
	kind, ok := query.FieldKindOf(e.Field)
	if !ok {
		return "", fmt.Errorf("字段 %s 在 store 里没有对应，不能执行", e.Field)
	}
	if e.Field == "unit" {
		return unitSQL(e, args)
	}
	switch kind {
	case query.FieldString:
		if e.Field == "project" {
			// The executor compares exactly whatever operator was written;
			// validation guarantees the value is non-empty.
			*args = append(*args, e.Value)
			return "EXISTS(SELECT 1 FROM members m WHERE m.asset_id=a.id AND m.project_id=?)", nil
		}
		col, ok := fieldColumns[e.Field]
		if !ok {
			return "", fmt.Errorf("字段 %s 在 store 里没有对应，不能执行", e.Field)
		}
		switch e.Op {
		case "=":
			*args = append(*args, likePattern(e.Value))
			return col + " LIKE ?", nil
		case "==":
			*args = append(*args, e.Value)
			return col + " = ?", nil
		case "!=":
			*args = append(*args, likePattern(e.Value))
			return col + " NOT LIKE ?", nil
		}
	case query.FieldEnum:
		if e.Field == "coverage" {
			return coverageSQL(e, projectID, args)
		}
		switch e.Op {
		case "==":
			*args = append(*args, e.Value)
			return "a.type = ?", nil
		case "!=":
			*args = append(*args, e.Value)
			return "a.type != ?", nil
		}
	case query.FieldNumeric:
		col, ok := fieldColumns[e.Field]
		if !ok {
			return "", fmt.Errorf("字段 %s 在 store 里没有对应，不能执行", e.Field)
		}
		n, err := strconv.ParseInt(e.Value, 10, 64) // validated at parse time
		if err != nil {
			return "", fmt.Errorf("字段 %s 的值 %q 不是整数：%v", e.Field, e.Value, err)
		}
		if e.Op == "=" || e.Op == "==" {
			*args = append(*args, n)
			return col + " = ?", nil
		}
		sqlOp, ok := numericOp(e.Op)
		if !ok {
			return "", fmt.Errorf("字段 %s 不支持运算符 %s", e.Field, e.Op)
		}
		*args = append(*args, n)
		return col + " " + sqlOp + " ?", nil
	}
	return "", fmt.Errorf("字段 %s 不支持运算符 %s", e.Field, e.Op)
}

// unitSQL builds the unit-name predicate. Membership rides the units table;
// a unit-less row holds NULL and stays outside every predicate — IN over a
// NULL is NULL, the same three-valued logic as the attrs fields.
func unitSQL(e query.Expr, args *[]any) (string, error) {
	inner := "SELECT u.id FROM units u WHERE u.name"
	switch e.Op {
	case "=", "==":
		if e.Op == "=" {
			*args = append(*args, likePattern(e.Value))
			return "a.unit_id IN (" + inner + " LIKE ?)", nil
		}
		*args = append(*args, e.Value)
		return "a.unit_id IN (" + inner + " = ?)", nil
	case "!=":
		*args = append(*args, likePattern(e.Value))
		return "a.unit_id IN (" + inner + " NOT LIKE ?)", nil
	}
	return "", fmt.Errorf("字段 unit 不支持运算符 %s", e.Op)
}

// coverageSQL builds the three-state coverage predicate. Inside a project
// scope membership means that project; across the whole library it means any
// project. The tested half is testedSQL — the one source of truth shared
// with Coverage(). Any operator other than == negates the state.
func coverageSQL(e query.Expr, projectID string, args *[]any) (string, error) {
	member := "EXISTS(SELECT 1 FROM members m WHERE m.asset_id=a.id"
	if projectID != "" {
		member += " AND m.project_id=?"
		*args = append(*args, projectID)
	}
	member += ")"
	var state string
	switch e.Value {
	case "tested":
		state = "(" + member + " AND " + testedSQL(projectID, args) + ")"
	case "untested":
		state = "(" + member + " AND NOT " + testedSQL(projectID, args) + ")"
	case "outside":
		state = "(NOT " + member + ")"
	default:
		return "", fmt.Errorf("coverage 的取值是 tested、untested、outside，收到 %q", e.Value)
	}
	if e.Op == "!=" {
		return "NOT " + state, nil
	}
	return state, nil
}

func numericOp(op string) (string, bool) {
	switch op {
	case "!=":
		return "!=", true
	case ">":
		return ">", true
	case ">=":
		return ">=", true
	case "<":
		return "<", true
	case "<=":
		return "<=", true
	}
	return "", false
}

// likePattern wraps a fuzzy value. As in the reference, % and _ inside the
// value keep acting as wildcards — no escaping layer exists.
func likePattern(v string) string {
	return "%" + v + "%"
}

func encodeCursor(id int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte("id:" + strconv.FormatInt(id, 10)))
}

func decodeCursor(s string) (int64, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return 0, query.Invalidf("游标无法解析：%v", err)
	}
	text := string(b)
	if !strings.HasPrefix(text, "id:") {
		return 0, query.Invalidf("游标无法解析：%q", s)
	}
	id, err := strconv.ParseInt(text[len("id:"):], 10, 64)
	if err != nil || id < 0 {
		return 0, query.Invalidf("游标无法解析：%q", s)
	}
	return id, nil
}
