package db

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestNewTransactionStopsWaitingWhenContextIsCancelled(t *testing.T) {
	dbx, _ := openFakeDB(t)
	dbx.SetMaxOpenConns(1)

	// Take the only connection, so the next transaction must wait for it.
	held, err := dbx.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		_, err := newTransaction(ctx, &fakeSessionFactory{db: dbx})
		done <- err
	}()

	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("newTransaction error = %v, want context.DeadlineExceeded", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("newTransaction kept waiting for a connection after its context was cancelled")
	}
	if got := dbx.Stats().WaitCount; got != 1 {
		t.Fatalf("pool wait count = %d, want 1", got)
	}
}

func TestNewTransactionReadsTheTransactionID(t *testing.T) {
	dbx, _ := openFakeDB(t)

	tx, err := newTransaction(context.Background(), &fakeSessionFactory{db: dbx})
	if err != nil {
		t.Fatal(err)
	}
	if got := tx.TxID(); got != 42 {
		t.Fatalf("txid = %d, want 42", got)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if got := dbx.Stats().InUse; got != 0 {
		t.Fatalf("connections in use after rollback = %d, want 0", got)
	}
}
