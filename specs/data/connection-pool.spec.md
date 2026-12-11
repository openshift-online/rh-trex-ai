# Database Connection Pool Specification

**Date:** 2026-12-09
**Status:** Active
**ID:** DA-003
**Related:** [DAO Pattern](dao-pattern.spec.md)
**Implements:** `pkg/config/db.go`, `pkg/db/pool.go`, `pkg/db/transactions.go`, `pkg/db/db_session/*.go`

---

## Purpose

Define how the API server sizes and recycles its PostgreSQL connection pool, and how a request waits for a connection.

## Requirements

### Requirement: Configurable Pool Settings

The database configuration SHALL expose four pool settings, each with a flag on `serve` and `migrate`:

| Setting | Flag | Default | `0` means |
|---------|------|---------|-----------|
| `MaxOpenConnections` | `--db-max-open-connections` | 50 | no limit |
| `MaxIdleConnections` | `--db-max-idle-connections` | 10 | keep no idle connections |
| `ConnMaxIdleTime` | `--db-conn-max-idle-time` | 5m | no limit |
| `ConnMaxLifetime` | `--db-conn-max-lifetime` | 30m | no limit |

#### Scenario: Defaults
- GIVEN no pool flags
- WHEN the server starts
- THEN the pool SHALL allow 50 open connections, keep up to 10 idle, close a connection idle for 5 minutes, and close a connection 30 minutes after it was opened

#### Scenario: Negative values are rejected
- GIVEN `--db-max-idle-connections`, `--db-conn-max-idle-time` or `--db-conn-max-lifetime` set to a negative value
- WHEN the configuration is validated at startup
- THEN validation SHALL fail with a `ConfigValidationError` naming the flag

### Requirement: Every Session Factory Applies the Settings

The production, test and testcontainer session factories SHALL apply all four settings through `db.ConfigurePool`.

#### Scenario: A burst reuses idle connections
- GIVEN `MaxIdleConnections` is 3
- WHEN 5 connections are checked out at once and then returned
- THEN 3 SHALL stay idle in the pool and 2 SHALL be closed
- AND a second burst of 5 SHALL dial only 2 new connections

#### Scenario: Idle cap never exceeds the open cap
- GIVEN `MaxIdleConnections` is larger than `MaxOpenConnections`
- THEN the pool SHALL keep at most `MaxOpenConnections` idle connections

### Requirement: TLS Failures Do Not Downgrade the Connection

When `--db-sslmode` is not `disable`, a failure to open the database connection SHALL be fatal. The session factory SHALL NOT retry with `sslmode=disable`.

#### Scenario: Root certificate cannot be read
- GIVEN `--db-sslmode=verify-full` and a `--db-rootcert` path that does not exist
- WHEN the server starts
- THEN it SHALL log the connection error and exit
- AND it SHALL NOT open a plaintext connection to the database

### Requirement: Request Transactions Honour Cancellation

`newTransaction` SHALL begin the request transaction with the request context (`BeginTx(ctx, nil)`).

#### Scenario: Waiting at the open-connection cap
- GIVEN every connection allowed by `MaxOpenConnections` is in use
- WHEN a request begins its transaction and its context is cancelled while it waits
- THEN `newTransaction` SHALL return the context error instead of waiting for a connection

#### Scenario: Transaction ID read fails
- GIVEN the transaction began
- WHEN reading `txid_current()` fails
- THEN the transaction SHALL be rolled back so its connection returns to the pool

## Design Decisions

| Decision | Rationale |
|----------|-----------|
| Idle default 10, not database/sql's 2 | With 2 idle, any burst above 2 parallel requests closes connections on return and redials them next time; the dial (TCP + TLS + auth) adds latency under load |
| Idle time 5m, lifetime 30m | Idle connections drain after a burst, and long-lived ones are recycled so server-side restarts, failovers and credential rotation are picked up |
| Open cap unchanged at 50 | The worst-case number of connections per instance stays the same |
| `BeginTx(ctx)` instead of `Begin()` | A request whose client gave up stops holding a place in the connection wait queue. database/sql also rolls the transaction back if the context is cancelled before it is resolved, so a cancelled request does not commit partial work |
