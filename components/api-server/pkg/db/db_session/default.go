package db_session

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/lib/pq"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/config"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	trexlogger "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/logger"
)

type Default struct {
	config *config.DatabaseConfig

	g2 *gorm.DB
	// Direct database connection.
	// It is used:
	// - to setup/close connection because GORM V2 removed gorm.Close()
	// - to work with pq.CopyIn because connection returned by GORM V2 gorm.DB() in "not the same"
	db *sql.DB
}

var _ db.SessionFactory = &Default{}

func NewProdFactory(config *config.DatabaseConfig) *Default {
	conn := &Default{}
	conn.Init(config)
	return conn
}

// openGorm opens the connection once, with the configured sslmode. It never
// retries with TLS off.
func openGorm(config *config.DatabaseConfig) (*gorm.DB, error) {
	return gorm.Open(postgres.New(postgres.Config{
		DSN:                  config.ConnectionString(config.SSLMode != disable),
		PreferSimpleProtocol: true,
	}), &gorm.Config{
		PrepareStmt:          false,
		FullSaveAssociations: false,
		// Send SQL logs through slog with the statement context, without
		// color codes. New() silences sessions unless DB debug is on.
		Logger: trexlogger.NewGormLogger(),
	})
}

// Init will initialize a singleton connection as needed and return the same instance.
// Go includes database connection pooling in the platform. Gorm uses the same and provides a method to
// clone a connection via New(), which is safe for use by concurrent Goroutines.
func (f *Default) Init(config *config.DatabaseConfig) {
	// Only the first time
	once.Do(func() {
		g2, err := openGorm(config)
		if err != nil {
			// No plaintext retry: a bad or missing CA must not downgrade the
			// connection to sslmode=disable (specs/data/connection-pool.spec.md).
			slog.Error("GORM failed to connect to the database",
				"dialect", config.Dialect,
				"database", config.Name,
				"connection_string", config.LogSafeConnectionString(config.SSLMode != disable),
				"error", err)
			os.Exit(1)
		}

		dbx, err := g2.DB()
		if err != nil {
			slog.Error("Failed to get underlying *sql.DB", "error", err)
			os.Exit(1)
		}
		db.ConfigurePool(dbx, config)

		f.config = config
		f.g2 = g2
		f.db = dbx

		// Install cross-cutting GORM plugins (such as OpenTelemetry tracing) on
		// the base connection, once, so per-request New(ctx) sessions inherit
		// them. Registration is opt-in via db.RegisterGormPlugin; with none
		// registered this is a no-op.
		db.ApplyGormPlugins(g2)
	})
}

func (f *Default) DirectDB() *sql.DB {
	return f.db
}

func waitForNotification(ctx context.Context, l *pq.Listener, callback func(id string)) bool {
	select {
	case <-ctx.Done():
		return false
	case n := <-l.Notify:
		if n != nil {
			slog.InfoContext(ctx, "Received data from channel", "channel", n.Channel, "data", n.Extra)
			callback(n.Extra)
		}
		return true
	case <-time.After(10 * time.Second):
		go func() {
			if err := l.Ping(); err != nil {
				slog.DebugContext(ctx, "Listener ping error", "error", err)
			}
		}()
		return true
	}
}

func newListener(ctx context.Context, connstr, channel string, callback func(id string)) {
	plog := func(ev pq.ListenerEventType, err error) {
		if err != nil {
			slog.ErrorContext(ctx, "Database listener error", "error", err)
		}
	}
	listener := pq.NewListener(connstr, 10*time.Second, time.Minute, plog)
	if err := listener.Listen(channel); err != nil {
		slog.ErrorContext(ctx, "Failed to listen on database channel", "channel", channel, "error", err)
		os.Exit(1)
	}

	slog.InfoContext(ctx, "Starting channeling monitor", "channel", channel)
	for waitForNotification(ctx, listener, callback) {
	}

	if err := listener.Close(); err != nil {
		slog.DebugContext(ctx, "Error closing listener", "error", err)
	}
	slog.InfoContext(ctx, "Stopped channeling monitor", "channel", channel)
}

func (f *Default) NewListener(ctx context.Context, channel string, callback func(id string)) {
	newListener(ctx, f.config.ConnectionString(true), channel, callback)
}

func (f *Default) New(ctx context.Context) *gorm.DB {
	conn := f.g2.Session(&gorm.Session{
		Context: ctx,
		Logger:  f.g2.Logger.LogMode(logger.Silent),
	})
	conn = db.BindTransaction(ctx, conn)
	if f.config.Debug {
		conn = conn.Debug()
	}
	return conn
}

func (f *Default) CheckConnection() error {
	return f.g2.Exec("SELECT 1").Error
}

// Close will close the connection to the database.
// THIS MUST **NOT** BE CALLED UNTIL THE SERVER/PROCESS IS EXITING!!
// This should only ever be called once for the entire duration of the application and only at the end.
func (f *Default) Close() error {
	return f.db.Close()
}

func (f *Default) ResetDB() {
	panic("ResetDB is not implemented for non-integration-test env")
}
