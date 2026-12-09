package query

import (
	"strings"

	"github.com/c1ayooo/4zassets/model"
)

// FieldKind classifies what a field's value means, which operators the
// validator accepts for it, and how the store executor plans it.
type FieldKind string

const (
	// FieldString takes "= fuzzy (LIKE)", "== exact", "!= exclude fuzzy".
	FieldString FieldKind = "string"
	// FieldNumeric takes all six comparisons plus equality spellings; the
	// value must be an integer.
	FieldNumeric FieldKind = "numeric"
	// FieldEnum is a closed value set: only "== exact" and "!= exclude"
	// are accepted — fuzzy matching on an enum would silently misbehave
	// (a LIKE '%tested%' also hits 'untested') — and the value must be
	// one of the set, so a typo cannot parse into a query that matches
	// nothing.
	FieldEnum FieldKind = "enum"
)

// fieldKinds is the field catalog. Every field here has a concrete column or
// attribute in the store executor; anything not listed falls back to
// bare-text search at parse time. Fields the store cannot answer
// deliberately do not exist: accepting them would parse into queries that
// match nothing — a silent failure.
var fieldKinds = map[string]FieldKind{
	"type":         FieldEnum,
	"domain":       FieldString,
	"root_domain":  FieldString,
	"ip":           FieldString,
	"port":         FieldNumeric,
	"url":          FieldString,
	"service_type": FieldString,
	"method":       FieldString,
	"path":         FieldString,
	"app_name":     FieldString,
	"bundle_id":    FieldString,
	"record_type":  FieldString,
	// project takes the shell's string project ids (p1, …): the executor
	// compares exactly whatever operator was written, and validation
	// refuses an empty value.
	"project": FieldString,
	// unit matches the operator-defined ownership group by its normalized
	// name; the executor joins the units table.
	"unit":     FieldString,
	"coverage": FieldEnum,
}

// fieldValues pins the closed value sets of the enum fields: entity types
// come from the model's own constants, coverage's three states are the
// Coverage() states.
var fieldValues = map[string][]string{
	"type": {
		string(model.TypeRootDomain),
		string(model.TypeSubdomain),
		string(model.TypeIP),
		string(model.TypeService),
		string(model.TypeApp),
		string(model.TypeEndpoint),
	},
	"coverage": {"tested", "untested", "outside"},
}

// FieldKindOf resolves a field name (case-insensitive) to its kind, so the
// store layer can plan execution without touching the parser. Unknown names
// report false — at parse time they are bare-text tokens, not fields.
func FieldKindOf(name string) (FieldKind, bool) {
	k, ok := fieldKinds[strings.ToLower(name)]
	return k, ok
}

// FieldValues returns the closed value set of an enum field, or false for
// non-enum fields. The executor uses the same list, so parse-time and
// run-time can never disagree about what an enum accepts.
func FieldValues(name string) ([]string, bool) {
	values, ok := fieldValues[strings.ToLower(name)]
	return values, ok
}
