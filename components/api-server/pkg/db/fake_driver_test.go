package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"io"

	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/config"
)

// fakeDriver is an in-memory database/sql driver. It counts dialled
// connections and answers every query with one int64 row, enough for
// "select txid_current()".
type fakeDriver struct {
	opened atomic.Int64
}

var fakeDriverSeq atomic.Int64

// openFakeDB registers a fresh fakeDriver and opens a *sql.DB on it.
func openFakeDB(t *testing.T) (*sql.DB, *fakeDriver) {
	t.Helper()
	d := &fakeDriver{}
	name := fmt.Sprintf("trex-fake-%d", fakeDriverSeq.Add(1))
	sql.Register(name, d)
	dbx, err := sql.Open(name, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dbx.Close() })
	return dbx, d
}

func (d *fakeDriver) Open(string) (driver.Conn, error) {
	d.opened.Add(1)
	return fakeConn{}, nil
}

type fakeConn struct{}

func (fakeConn) Prepare(string) (driver.Stmt, error) { return fakeStmt{}, nil }
func (fakeConn) Close() error                        { return nil }
func (fakeConn) Begin() (driver.Tx, error)           { return fakeTx{}, nil }

type fakeTx struct{}

func (fakeTx) Commit() error   { return nil }
func (fakeTx) Rollback() error { return nil }

type fakeStmt struct{}

func (fakeStmt) Close() error                               { return nil }
func (fakeStmt) NumInput() int                              { return -1 }
func (fakeStmt) Exec([]driver.Value) (driver.Result, error) { return driver.RowsAffected(0), nil }
func (fakeStmt) Query([]driver.Value) (driver.Rows, error)  { return &fakeRows{}, nil }

type fakeRows struct{ done bool }

func (*fakeRows) Columns() []string { return []string{"txid"} }
func (*fakeRows) Close() error      { return nil }
func (r *fakeRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	dest[0] = int64(42)
	return nil
}

// fakeSessionFactory serves only DirectDB, which is all newTransaction uses.
type fakeSessionFactory struct {
	db *sql.DB
}

var _ SessionFactory = &fakeSessionFactory{}

func (f *fakeSessionFactory) Init(*config.DatabaseConfig)                       {}
func (f *fakeSessionFactory) DirectDB() *sql.DB                                 { return f.db }
func (f *fakeSessionFactory) New(context.Context) *gorm.DB                      { return nil }
func (f *fakeSessionFactory) CheckConnection() error                            { return nil }
func (f *fakeSessionFactory) Close() error                                      { return nil }
func (f *fakeSessionFactory) ResetDB()                                          {}
func (f *fakeSessionFactory) NewListener(context.Context, string, func(string)) {}
