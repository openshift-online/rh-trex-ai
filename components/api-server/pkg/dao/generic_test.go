package dao

import (
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	. "github.com/onsi/gomega"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
)

type orderTestModel struct {
	api.Meta
	Species string
}

func (orderTestModel) TableName() string { return "dinosaurs" }

func dryRunDao(t *testing.T) *sqlGenericDao {
	sqlDB, _, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	g, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{
		DryRun: true,
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("gorm: %v", err)
	}
	return &sqlGenericDao{g2: g.Model(&orderTestModel{})}
}

// TestOrderByQuotesColumns checks that OrderBy sends the column to GORM as a
// quoted identifier, not as raw SQL text.
func TestOrderByQuotesColumns(t *testing.T) {
	RegisterTestingT(t)
	d := dryRunDao(t)
	d.OrderBy("species desc")
	d.OrderBy("dinosaurs.id asc")

	var list []orderTestModel
	stmt := d.g2.Find(&list).Statement
	Expect(stmt.Error).ToNot(HaveOccurred())
	Expect(stmt.SQL.String()).To(ContainSubstring(`ORDER BY "species" DESC,"dinosaurs"."id"`))
}

// TestOrderByRejectsRawSQL checks the second line of defense: a term that is
// not "<field> [asc|desc]" is never added to the query, and the query fails.
func TestOrderByRejectsRawSQL(t *testing.T) {
	RegisterTestingT(t)
	d := dryRunDao(t)
	d.OrderBy("(SELECT/**/1)")

	var list []orderTestModel
	stmt := d.g2.Find(&list).Statement
	Expect(stmt.Error).To(HaveOccurred())
	Expect(stmt.SQL.String()).ToNot(ContainSubstring("SELECT/**/1"))

	var total int64
	Expect(d.Count(&orderTestModel{}, &total)).To(HaveOccurred())
}
