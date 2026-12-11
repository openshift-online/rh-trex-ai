package db_session

import (
	"net"
	"sync/atomic"
	"testing"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/config"
)

// With an unreadable root cert, the client must fail without ever dialing the
// server. The old code retried with sslmode=disable, a plaintext connection.
func TestOpenGormDoesNotFallBackToPlaintext(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var conns int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			atomic.AddInt32(&conns, 1)
			buf := make([]byte, 8)
			_, _ = c.Read(buf)
			_, _ = c.Write([]byte("N")) // SSL not supported (a plaintext retry would land here)
			c.Close()
		}
	}()

	addr := ln.Addr().(*net.TCPAddr)
	cfg := config.NewDatabaseConfig()
	cfg.Host, cfg.Port = "127.0.0.1", addr.Port
	cfg.Username, cfg.Password, cfg.Name = "u", "p", "d"
	cfg.SSLMode = "verify-full"
	cfg.RootCertFile = "/nonexistent/db.rootcert"

	if _, err := openGorm(cfg); err == nil {
		t.Fatal("expected a connection error")
	}
	if n := atomic.LoadInt32(&conns); n != 0 {
		t.Fatalf("expected no connection attempt, got %d (plaintext retry?)", n)
	}
}
