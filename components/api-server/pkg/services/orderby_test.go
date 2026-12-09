package services

import (
	"context"
	"reflect"
	"testing"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/dao"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	dbmocks "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db/mocks"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

func TestSortableColumnsFromSchema(t *testing.T) {
	RegisterTestingT(t)
	cols, err := sortableColumns(reflect.TypeOf(testModel{}), "testModel")
	Expect(err).ToNot(HaveOccurred())
	Expect(cols).To(HaveKey("id"))
	Expect(cols).To(HaveKey("created_at"))
	Expect(cols).To(HaveKey("species"))
	Expect(cols).ToNot(HaveKey("created_by"))
}

func TestRegisterOrderByFields(t *testing.T) {
	RegisterTestingT(t)
	t.Cleanup(func() {
		extraOrderByMu.Lock()
		delete(extraOrderByFields, "orderByRegTest")
		extraOrderByMu.Unlock()
	})

	Expect(RegisterOrderByFields("orderByRegTest", "created_by")).To(Succeed())
	cols, err := sortableColumns(reflect.TypeOf(testModel{}), "orderByRegTest")
	Expect(err).ToNot(HaveOccurred())
	Expect(cols).To(HaveKey("created_by"))
	Expect(cols).To(HaveKey("species"))

	// The cached column set of the model is not changed by registration.
	base, err := columnsOf(reflect.TypeOf(testModel{}))
	Expect(err).ToNot(HaveOccurred())
	Expect(base).ToNot(HaveKey("created_by"))

	Expect(RegisterOrderByFields("orderByRegTest", "ok", "bad name")).ToNot(Succeed())
	cols, _ = sortableColumns(reflect.TypeOf(testModel{}), "orderByRegTest")
	Expect(cols).ToNot(HaveKey("ok"), "a failed registration registers nothing")
}

func TestBuildOrderBy(t *testing.T) {
	RegisterTestingT(t)
	var dbFactory db.SessionFactory = dbmocks.NewMockSessionFactory()
	defer func() { _ = dbFactory.Close() }()
	g := dao.NewGenericDao(&dbFactory)
	svc := sqlGenericService{genericDao: g}

	run := func(orderBy ...string) *errors.ServiceError {
		var list []testModel
		listCtx, model, serviceErr := svc.newListContext(context.Background(), "", &ListArguments{OrderBy: orderBy}, &list)
		Expect(serviceErr).ToNot(HaveOccurred())
		// TestSQLTranslation writes into the shared allFieldsAllowed map;
		// use a fresh deny list so test order does not matter.
		noneDisallowed := map[string]string{}
		listCtx.disallowedFields = &noneDisallowed
		d := g.GetInstanceDao(context.Background(), model)
		_, serviceErr = svc.buildOrderBy(listCtx, &d)
		return serviceErr
	}

	Expect(run("species desc", "dinosaurs.id")).To(BeNil())

	for _, bad := range []string{
		"(SELECT/**/1)",
		"id\t(SELECT 1)",
		"bogus",
		"users.id",
	} {
		err := run("species", bad)
		Expect(err).ToNot(BeNil(), "orderBy %q", bad)
		Expect(err.Code).To(Equal(errors.ErrorBadRequest))
	}
}
