package query

import (
	"strings"
	"testing"
)

// TestValidateAcceptsWellFormedQueries walks the whole op × kind matrix the
// grammar allows: the three text operators on string fields, all six
// comparisons on numeric fields, exact operators with pinned values on enum
// fields, integer IDs, quoted literals and bare text.
func TestValidateAcceptsWellFormedQueries(t *testing.T) {
	valid := []string{
		"",
		"example",
		"domain=example.com",
		"domain==example.com",
		"root_domain!=sub.example.com",
		"port>8080",
		"port>=8080",
		"port<8080",
		"port<=8080",
		"port==443",
		"port!=443",
		"type==service",
		"type!=endpoint",
		"coverage==tested",
		"coverage!=outside",
		"project=12",
		"project==12",
		"project==p1",
		`url="https://example.com" AND port<1000`,
		"(domain=a OR ip=b) AND port>1",
		"b AND (c OR (d AND e))",
	}
	for _, q := range valid {
		if err := Validate(q); err != nil {
			t.Errorf("Validate(%q) = %v, want nil", q, err)
		}
	}
}

// TestValidateRejectsNonIntegerValues pins the value checks: numeric fields
// need integers, and the error names the field with the clause's position.
func TestValidateRejectsNonIntegerValues(t *testing.T) {
	tests := []struct{ query, field string }{
		{"port=abc", "port"},
		{"port>1.5", "port"},
	}
	for _, tc := range tests {
		err := Validate(tc.query)
		if err == nil {
			t.Fatalf("Validate(%q): want error", tc.query)
		}
		if !strings.Contains(err.Error(), "整数值") || !strings.Contains(err.Error(), tc.field) {
			t.Errorf("Validate(%q): error %q does not name the integer requirement for %s", tc.query, err, tc.field)
		}
		if !strings.Contains(err.Error(), "1:1") {
			t.Errorf("Validate(%q): error %q lacks the clause position", tc.query, err)
		}
	}
}

// TestValidateRejectsEmptyProject pins the project field's value rule: the
// shell's project ids are strings (p1, …), and an empty value would silently
// mean "no filter" instead of a project. A valueless `project=` is not a
// field clause at all — it parses as bare text, like every other field-less
// equals — so only the quoted empty literal reaches validation.
func TestValidateRejectsEmptyProject(t *testing.T) {
	err := Validate(`project==""`)
	if err == nil {
		t.Fatalf(`Validate: want error for project==""`)
	}
	if !strings.Contains(err.Error(), "project") {
		t.Errorf("error %q does not name the project field", err)
	}
}

// TestValidateRejectsWrongOperators pins the operator checks per kind:
// comparisons on string fields and fuzzy operators on enum fields are
// refused, with the kind named.
func TestValidateRejectsWrongOperators(t *testing.T) {
	tests := []struct{ query, want string }{
		{"domain>abc", "字符串字段 domain 不支持运算符 >"},
		{"domain>=abc", "字符串字段 domain 不支持运算符 >="},
		{"url<a", "字符串字段 url 不支持运算符 <"},
		{"type=service", "枚举字段 type 只支持 == 与 !="},
		{"coverage>tested", "枚举字段 coverage 只支持 == 与 !="},
	}
	for _, tc := range tests {
		err := Validate(tc.query)
		if err == nil {
			t.Fatalf("Validate(%q): want error", tc.query)
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Validate(%q): error %q, want mention of %q", tc.query, err, tc.want)
		}
	}
}

// TestValidateRejectsUnknownEnumValues pins the closed value sets: a typo in
// an enum value must fail validation instead of parsing into a query that
// matches nothing.
func TestValidateRejectsUnknownEnumValues(t *testing.T) {
	tests := []struct{ query, want string }{
		{"type==host", "取值是"},
		{"type==Service", "取值是"},
		{"coverage==ok", "取值是"},
		{"coverage==untest", "取值是"},
	}
	for _, tc := range tests {
		err := Validate(tc.query)
		if err == nil {
			t.Fatalf("Validate(%q): want error", tc.query)
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Validate(%q): error %q, want mention of %q", tc.query, err, tc.want)
		}
	}
}

// TestValidateReportsTheFirstBadLeaf pins early-stop: the first bad clause
// in pre-order wins, at its own position.
func TestValidateReportsTheFirstBadLeaf(t *testing.T) {
	err := Validate("port=8080 AND domain>x OR type=y")
	if err == nil {
		t.Fatalf("Validate: want error")
	}
	if !strings.Contains(err.Error(), "domain") || strings.Contains(err.Error(), "type") {
		t.Errorf("error = %q, want the first bad leaf (domain), not type", err)
	}
}
