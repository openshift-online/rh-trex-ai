package db

import (
	"database/sql"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/config"
)

// ConfigurePool applies the connection pool settings of c to dbx.
//
// The open cap is set first: database/sql lowers the idle cap to the open cap
// when the idle cap is larger, so the order keeps the configured idle value
// whenever it fits.
func ConfigurePool(dbx *sql.DB, c *config.DatabaseConfig) {
	dbx.SetMaxOpenConns(c.MaxOpenConnections)
	dbx.SetMaxIdleConns(c.MaxIdleConnections)
	dbx.SetConnMaxIdleTime(c.ConnMaxIdleTime)
	dbx.SetConnMaxLifetime(c.ConnMaxLifetime)
}
