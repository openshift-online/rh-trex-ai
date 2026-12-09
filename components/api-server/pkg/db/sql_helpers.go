package db

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"

	"github.com/jinzhu/inflection"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/yaacov/tree-search-language/pkg/tsl"
	"gorm.io/gorm"
)

// Check if a field name starts with properties.
func startsWithProperties(s string) bool {
	return strings.HasPrefix(s, "properties.")
}

// hasProperty return true if node has a property identifier on left hand side.
func hasProperty(n tsl.Node) bool {
	// Get the left side operator.
	l, ok := n.Left.(tsl.Node)
	if !ok {
		return false
	}

	// If left side hand is not a `properties` identifier, return.
	if l.Func != tsl.IdentOp || !startsWithProperties(l.Left.(string)) {
		return false
	}

	return true
}

// propertyFieldPattern is the only accepted form of a JSON properties field.
var propertyFieldPattern = regexp.MustCompile(`^properties ->> '[A-Za-z0-9_.-]+'$`)

// getField gets the sql field associated with a name.
func getField(name string, disallowedFields map[string]string) (field string, err *errors.ServiceError) {
	// We want to accept names with trailing and leading spaces
	trimmedName := strings.Trim(name, " ")

	// Check for properties ->> '<some field name>'. Only the exact form built by
	// propertiesNodeConverter is accepted, with a plain property name, so the
	// quoted name can never close its quote and add SQL.
	if strings.HasPrefix(trimmedName, "properties ->>") {
		if !propertyFieldPattern.MatchString(trimmedName) {
			err = errors.BadRequest("invalid properties field name")
			return
		}
		field = trimmedName
		return
	}

	// Check for nested field, e.g., subscription_labels.key
	checkName := trimmedName
	fieldParts := strings.Split(trimmedName, ".")
	if len(fieldParts) > 2 {
		err = errors.BadRequest("%s is not a valid field name", name)
		return
	}
	if len(fieldParts) > 1 {
		checkName = fieldParts[1]
	}

	// Check for allowed fields
	_, ok := disallowedFields[checkName]
	if ok {
		err = errors.BadRequest("%s is not a valid field name", name)
		return
	}
	field = trimmedName
	return
}

// propertiesNodeConverter converts a node with a properties identifier
// to a properties node.
//
// For example, it will convert:
// ( properties.<name> = <value> ) to
// ( properties ->> <name> = <value> )
func propertiesNodeConverter(n tsl.Node) tsl.Node {

	// Get the left side operator.
	l, ok := n.Left.(tsl.Node)
	if !ok {
		return n
	}

	// Get the property name.
	propetyName := l.Left.(string)[11:]

	// Build a new node that converts:
	// ( properties.<name> = <value> ) to
	// ( properties ->> <name> = <value> )
	propertyNode := tsl.Node{
		Func: n.Func,
		Left: tsl.Node{
			Func: tsl.IdentOp,
			Left: fmt.Sprintf("properties ->> '%s'", propetyName),
		},
		Right: n.Right,
	}

	return propertyNode
}

// FieldNameWalk walks on the filter tree and check/replace
// the search fields names:
// a. the the field name is valid.
// b. replace the field name with the SQL column name.
func FieldNameWalk(
	n tsl.Node,
	disallowedFields map[string]string) (newNode tsl.Node, err *errors.ServiceError) {

	var field string
	var l, r tsl.Node

	// Check for properties.<name> = <value> nodes, and convert them to
	// ( properties ->> <name> = <value> )
	// nodes.
	if hasProperty(n) {
		n = propertiesNodeConverter(n)
	}

	switch n.Func {
	case tsl.IdentOp:
		// If this is an Identifier, check field name is a string.
		userFieldName, ok := n.Left.(string)
		if !ok {
			err = errors.BadRequest("Identifier name must be a string")
			return
		}

		// Check field name in the disallowedFields field names.
		field, err = getField(userFieldName, disallowedFields)
		if err != nil {
			return
		}

		// Replace identifier name.
		newNode = tsl.Node{Func: tsl.IdentOp, Left: field}
	case tsl.StringOp, tsl.NumberOp:
		// This are leafs, just return.
		newNode = tsl.Node{Func: n.Func, Left: n.Left}
	default:
		// o/w continue walking the tree.
		if n.Left != nil {
			l, err = FieldNameWalk(n.Left.(tsl.Node), disallowedFields)
			if err != nil {
				return
			}
		}

		// Add right child(ren) if exist.
		if n.Right != nil {
			switch v := n.Right.(type) {
			case tsl.Node:
				// It's a regular node, just add it.
				r, err = FieldNameWalk(v, disallowedFields)
				if err != nil {
					return
				}

				newNode = tsl.Node{Func: n.Func, Left: l, Right: r}
			case []tsl.Node:
				// It's a list of nodes, some TSL operators have multiple RHS arguments
				// for example `IN` and `BETWEEN`. If this operator has a list of arguments,
				// loop over the list, and add all nodes.
				var rr []tsl.Node

				// Add all nodes in the right side array.
				for _, e := range v {
					r, err = FieldNameWalk(e, disallowedFields)
					if err != nil {
						return
					}

					rr = append(rr, r)
				}

				newNode = tsl.Node{Func: n.Func, Left: l, Right: rr}
			default:
				// We only support `Node` and `[]Node` types for the right hand side,
				// of TSL operators. If here than this is an unsupported right hand side
				// type.
				err = errors.BadRequest("unsupported right hand side type in search query")
			}
		} else {
			// If here than `n.Right` is nil. This is a legit type of node,
			// we just need to ignore the right hand side, and continue walking the
			// tree.
			newNode = tsl.Node{Func: n.Func, Left: l}
		}
	}

	return
}

// orderFieldPattern is the only shape an orderBy field may take: a column name,
// optionally qualified by a table name. Anything else (parentheses, quotes,
// comments, operators, function calls) is rejected before it can reach SQL.
var orderFieldPattern = regexp.MustCompile(`^[a-z_][a-z0-9_]*(\.[a-z_][a-z0-9_]*)?$`)

// OrderTerm is one parsed "<field> [asc|desc]" term of an orderBy argument.
// Table is empty for a bare column.
type OrderTerm struct {
	Table  string
	Column string
	Desc   bool
}

// Field returns the term's field as the caller wrote it: "column" or
// "table.column".
func (t OrderTerm) Field() string {
	if t.Table == "" {
		return t.Column
	}
	return t.Table + "." + t.Column
}

// String renders the term as "<field> asc|desc".
func (t OrderTerm) String() string {
	if t.Desc {
		return t.Field() + " desc"
	}
	return t.Field() + " asc"
}

// ParseOrderTerm parses one "<field> [asc|desc]" term. It checks only the
// syntax: the field must match orderFieldPattern and the direction must be asc
// or desc (any letter case). Any whitespace separates the two parts. It never
// echoes the input in its error, because the input is attacker-controlled.
func ParseOrderTerm(userArg string) (OrderTerm, *errors.ServiceError) {
	parts := strings.Fields(userArg)
	if len(parts) != 1 && len(parts) != 2 {
		return OrderTerm{}, errors.BadRequest("invalid orderBy term: use '<field> [asc|desc]'")
	}

	field := strings.ToLower(parts[0])
	if !orderFieldPattern.MatchString(field) {
		return OrderTerm{}, errors.BadRequest("invalid orderBy field: use a column name")
	}

	term := OrderTerm{Column: field}
	if table, column, qualified := strings.Cut(field, "."); qualified {
		term.Table, term.Column = table, column
	}

	if len(parts) == 2 {
		switch strings.ToLower(parts[1]) {
		case "asc":
		case "desc":
			term.Desc = true
		default:
			return OrderTerm{}, errors.BadRequest("invalid orderBy direction: use asc or desc")
		}
	}
	return term, nil
}

// OrderByFields lists what a resource list may be sorted by.
type OrderByFields struct {
	// Table is the resource's own table. "Table.column" is accepted as a
	// qualified form of "column"; no other table qualifier is accepted.
	Table string
	// Columns holds every sortable name: the model's real columns plus any
	// extra names registered for the resource.
	Columns map[string]bool
}

// cleanOrderBy parses one orderBy term and checks it against the allowed
// fields. It fails closed: a name that is not in allowed.Columns is rejected,
// even if it is not in disallowedFields.
func cleanOrderBy(userArg string, allowed OrderByFields, disallowedFields map[string]string) (string, *errors.ServiceError) {
	term, err := ParseOrderTerm(userArg)
	if err != nil {
		return "", err
	}
	if term.Table != "" && term.Table != allowed.Table {
		return "", errors.BadRequest("%s is not a sortable field", term.Field())
	}
	if !allowed.Columns[term.Column] {
		return "", errors.BadRequest("%s is not a sortable field", term.Field())
	}
	if _, denied := disallowedFields[term.Column]; denied {
		return "", errors.BadRequest("%s is not a sortable field", term.Field())
	}
	return term.String(), nil
}

// ArgsToOrderBy returns the cleaned orderBy list. Each term must be
// "<field> [asc|desc]", where the field is one of allowed.Columns, optionally
// qualified by allowed.Table, and is not in disallowedFields. Every returned
// term is in the form "<field> asc|desc".
func ArgsToOrderBy(
	orderByArgs []string,
	allowed OrderByFields,
	disallowedFields map[string]string) (orderBy []string, err *errors.ServiceError) {

	var order string
	if len(orderByArgs) != 0 {
		orderBy = []string{}
		for _, o := range orderByArgs {
			order, err = cleanOrderBy(o, allowed, disallowedFields)
			if err != nil {
				return nil, err
			}

			orderBy = append(orderBy, order)
		}
	}
	return
}

func GetTableName(g2 *gorm.DB) string {
	if g2.Statement.Parse(g2.Statement.Model) != nil {
		return "xxx"
	}
	if g2.Statement.Schema != nil {
		return g2.Statement.Schema.Table
	} else {
		name := reflect.TypeOf(g2.Statement.Model).Elem().Name()
		return inflection.Plural(strings.ToLower(name))
	}
}
