package services

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"sync"

	"gorm.io/gorm/schema"
)

var (
	// schemaCache holds parsed GORM schemas, shared by every list call.
	schemaCache sync.Map
	// modelColumns memoizes the column set of each model type.
	modelColumns sync.Map // reflect.Type -> map[string]bool

	extraOrderByMu     sync.RWMutex
	extraOrderByFields = map[string]map[string]bool{}

	extraOrderByFieldPattern = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)
)

// RegisterOrderByFields adds sortable names for a resource that are not
// columns of its model, for example a name that a custom GenericDao.OrderBy
// turns into a join. resourceType is the model's Go type name, the same key
// SearchDisallowedFields uses (for example "Dinosaur").
//
// By default a list may be sorted only by the model's real columns. Call this
// from an init function or plugin registration, before serving requests.
// It returns an error, and registers nothing, if a name is not a plain
// lower-case identifier.
func RegisterOrderByFields(resourceType string, fields ...string) error {
	for _, f := range fields {
		if !extraOrderByFieldPattern.MatchString(f) {
			return fmt.Errorf("register order by fields for %s: invalid field name %q", resourceType, f)
		}
	}

	extraOrderByMu.Lock()
	defer extraOrderByMu.Unlock()
	set := extraOrderByFields[resourceType]
	if set == nil {
		set = map[string]bool{}
		extraOrderByFields[resourceType] = set
	}
	for _, f := range fields {
		set[f] = true
	}
	return nil
}

// sortableColumns returns every name a list of modelType may be sorted by:
// the model's database columns, plus the names registered for it with
// RegisterOrderByFields. The returned map must not be modified.
func sortableColumns(modelType reflect.Type, resourceType string) (map[string]bool, error) {
	columns, err := columnsOf(modelType)
	if err != nil {
		return nil, err
	}

	extraOrderByMu.RLock()
	extra := extraOrderByFields[resourceType]
	extraOrderByMu.RUnlock()
	if len(extra) == 0 {
		return columns, nil
	}

	merged := make(map[string]bool, len(columns)+len(extra))
	for c := range columns {
		merged[c] = true
	}
	for c := range extra {
		merged[c] = true
	}
	return merged, nil
}

// columnsOf parses the GORM schema of modelType once and returns its column
// names. Embedded structs such as api.Meta and column tag overrides are
// honored; fields tagged `gorm:"-"` are not columns.
func columnsOf(modelType reflect.Type) (map[string]bool, error) {
	if cached, ok := modelColumns.Load(modelType); ok {
		return cached.(map[string]bool), nil
	}

	s, err := schema.Parse(reflect.New(modelType).Interface(), &schemaCache, schema.NamingStrategy{})
	if err != nil {
		return nil, fmt.Errorf("parse schema of %s: %w", modelType, err)
	}
	columns := make(map[string]bool, len(s.DBNames))
	for _, name := range s.DBNames {
		columns[strings.ToLower(name)] = true
	}
	modelColumns.Store(modelType, columns)
	return columns, nil
}
