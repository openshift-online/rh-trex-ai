package db

import (
	"strings"
	"testing"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

var testOrderByFields = OrderByFields{
	Table:   "dinosaurs",
	Columns: map[string]bool{"id": true, "species": true, "created_at": true},
}

func TestArgsToOrderByAccepts(t *testing.T) {
	RegisterTestingT(t)
	tests := map[string]string{
		"species":                 "species asc",
		"  species  ":             "species asc",
		"species desc":            "species desc",
		"species DESC":            "species desc",
		"Species Asc":             "species asc",
		"species\tdesc":           "species desc",
		"dinosaurs.id asc":        "dinosaurs.id asc",
		"created_at   desc":       "created_at desc",
		"DINOSAURS.CREATED_AT":    "dinosaurs.created_at asc",
		"species desc":            "species desc", // non-breaking space is whitespace
		"\nspecies\ndesc\n":       "species desc",
		"dinosaurs.species  DESC": "dinosaurs.species desc",
	}
	for in, want := range tests {
		got, err := ArgsToOrderBy([]string{in}, testOrderByFields, map[string]string{})
		Expect(err).ToNot(HaveOccurred(), "input %q", in)
		Expect(got).To(Equal([]string{want}), "input %q", in)
	}
}

// TestArgsToOrderByRejectsInjection covers payloads that the old space-split
// check let through as a single "field name".
func TestArgsToOrderByRejectsInjection(t *testing.T) {
	RegisterTestingT(t)
	payloads := []string{
		"(SELECT/**/1)",
		"(CASE/**/WHEN/**/(SELECT/**/1)=1/**/THEN/**/id/**/ELSE/**/species/**/END)",
		"id\t(SELECT 1)",
		"id;DROP/**/TABLE/**/dinosaurs",
		"id--",
		"id/**/desc",
		`"id"`,
		"lower(species)",
		"species asc nulls",
		"species sideways",
		"species desc, id",
		"1",
		"id::text",
		"properties ->> 'x'",
		"properties->>'x'",
		"dinosaurs.species.x",
		"",
		"   ",
	}
	for _, p := range payloads {
		_, err := ArgsToOrderBy([]string{p}, testOrderByFields, map[string]string{})
		Expect(err).To(HaveOccurred(), "payload %q", p)
		Expect(err.Code).To(Equal(errors.ErrorBadRequest), "payload %q", p)
		if strings.TrimSpace(p) != "" {
			Expect(err.Reason).ToNot(ContainSubstring(strings.TrimSpace(p)), "error must not echo payload %q", p)
		}
	}
}

func TestArgsToOrderByRejectsUnknownFields(t *testing.T) {
	RegisterTestingT(t)
	for _, in := range []string{
		"password",          // not a column
		"users.id",          // another table
		"pg_user.usename",   // a system table
		"accounts.username", // a related table is not sortable by qualifier
	} {
		_, err := ArgsToOrderBy([]string{in}, testOrderByFields, map[string]string{})
		Expect(err).To(HaveOccurred(), "input %q", in)
		Expect(err.Code).To(Equal(errors.ErrorBadRequest))
		Expect(err.Reason).To(Equal(in + " is not a sortable field"))
	}
}

func TestArgsToOrderByHonorsDisallowedFields(t *testing.T) {
	RegisterTestingT(t)
	_, err := ArgsToOrderBy([]string{"dinosaurs.species desc"}, testOrderByFields, map[string]string{"species": "species"})
	Expect(err).To(HaveOccurred())
	Expect(err.Code).To(Equal(errors.ErrorBadRequest))
}

func TestArgsToOrderByFailsClosedWithoutColumns(t *testing.T) {
	RegisterTestingT(t)
	_, err := ArgsToOrderBy([]string{"id"}, OrderByFields{}, map[string]string{})
	Expect(err).To(HaveOccurred())
}

func TestArgsToOrderByEmpty(t *testing.T) {
	RegisterTestingT(t)
	got, err := ArgsToOrderBy(nil, testOrderByFields, nil)
	Expect(err).ToNot(HaveOccurred())
	Expect(got).To(BeNil())
}

func TestGetFieldPropertiesForm(t *testing.T) {
	RegisterTestingT(t)
	field, err := getField("properties ->> 'color'", map[string]string{})
	Expect(err).ToNot(HaveOccurred())
	Expect(field).To(Equal("properties ->> 'color'"))

	for _, bad := range []string{
		"properties ->> 'a' OR 1=1 --'",
		"properties ->> 'a'') OR (''='",
		"properties ->> ''",
		"properties ->> 'a'; SELECT 1",
	} {
		_, err := getField(bad, map[string]string{})
		Expect(err).To(HaveOccurred(), "input %q", bad)
		Expect(err.Code).To(Equal(errors.ErrorBadRequest))
	}
}
