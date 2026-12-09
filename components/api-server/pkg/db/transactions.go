package db

import (
	"context"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db/transaction"
)

// By default do no roll back transaction.
// only perform rollback if explicitly set by g2.g2.MarkForRollback(ctx, err)
const defaultRollbackPolicy = false

// newTransaction constructs a new Transaction object.
func newTransaction(ctx context.Context, connection SessionFactory) (*transaction.Transaction, error) {
	if connection == nil {
		// This happens in non-integration tests
		return nil, nil
	}

	// BeginTx with the request context: a request that waits for a free
	// connection at the open-connection cap stops waiting when its context is
	// cancelled. database/sql also rolls the transaction back if the context
	// is cancelled before it is resolved.
	dbx := connection.DirectDB()
	tx, err := dbx.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}

	// current transaction ID set by postgres.  these are *not* distinct across time
	// and do get reset after postgres performs "vacuuming" to reclaim used IDs.
	var txid int64
	if err := tx.QueryRowContext(ctx, "select txid_current()").Scan(&txid); err != nil {
		// Give the connection back to the pool instead of leaking it.
		_ = tx.Rollback()
		return nil, err
	}

	return transaction.Build(tx, txid, defaultRollbackPolicy), nil
}
