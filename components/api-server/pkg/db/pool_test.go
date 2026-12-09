package db

import (
	"context"
	"testing"
	"time"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/config"
)

func TestConfigurePoolKeepsIdleConnectionsForReuse(t *testing.T) {
	ctx := context.Background()
	dbx, d := openFakeDB(t)
	cfg := config.NewDatabaseConfig()
	cfg.MaxIdleConnections = 3
	ConfigurePool(dbx, cfg)

	burst := func() {
		var conns []interface{ Close() error }
		for range 5 {
			c, err := dbx.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			conns = append(conns, c)
		}
		for _, c := range conns {
			_ = c.Close()
		}
	}

	burst()
	if got := dbx.Stats().Idle; got != 3 {
		t.Fatalf("idle connections after the burst = %d, want 3", got)
	}
	if got := dbx.Stats().MaxIdleClosed; got != 2 {
		t.Fatalf("connections closed above the idle cap = %d, want 2", got)
	}

	// A second burst of the same size reuses the 3 idle connections and
	// dials only 2 new ones.
	burst()
	if got := d.opened.Load(); got != 7 {
		t.Fatalf("connections dialled over two bursts = %d, want 7", got)
	}
	if got := dbx.Stats().MaxOpenConnections; got != cfg.MaxOpenConnections {
		t.Fatalf("open cap = %d, want %d", got, cfg.MaxOpenConnections)
	}
}

func TestConfigurePoolIdleCapNeverExceedsOpenCap(t *testing.T) {
	ctx := context.Background()
	dbx, _ := openFakeDB(t)
	cfg := config.NewDatabaseConfig()
	cfg.MaxOpenConnections = 2
	cfg.MaxIdleConnections = 10
	ConfigurePool(dbx, cfg)

	a, err := dbx.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b, err := dbx.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = a.Close()
	_ = b.Close()
	if got := dbx.Stats().Idle; got != 2 {
		t.Fatalf("idle connections = %d, want 2 (the open cap)", got)
	}
}

func TestConfigurePoolClosesConnectionsPastTheirLifetime(t *testing.T) {
	ctx := context.Background()
	dbx, d := openFakeDB(t)
	cfg := config.NewDatabaseConfig()
	cfg.ConnMaxLifetime = time.Millisecond
	ConfigurePool(dbx, cfg)

	c, err := dbx.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	time.Sleep(10 * time.Millisecond)

	// The idle connection is past its lifetime, so the pool closes it and
	// dials a new one.
	c, err = dbx.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	if got := d.opened.Load(); got != 2 {
		t.Fatalf("connections dialled = %d, want 2", got)
	}
	if got := dbx.Stats().MaxLifetimeClosed; got != 1 {
		t.Fatalf("connections closed for lifetime = %d, want 1", got)
	}
}

func TestConfigurePoolClosesConnectionsIdleTooLong(t *testing.T) {
	ctx := context.Background()
	dbx, _ := openFakeDB(t)
	cfg := config.NewDatabaseConfig()
	cfg.ConnMaxIdleTime = time.Millisecond
	ConfigurePool(dbx, cfg)

	c, err := dbx.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()

	// database/sql's cleaner runs at most once a second.
	deadline := time.Now().Add(5 * time.Second)
	for dbx.Stats().MaxIdleTimeClosed == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("idle connection not closed after its idle time; stats %+v", dbx.Stats())
		}
		time.Sleep(50 * time.Millisecond)
	}
	if got := dbx.Stats().Idle; got != 0 {
		t.Fatalf("idle connections = %d, want 0", got)
	}
}
