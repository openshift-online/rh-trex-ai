# DAO Pattern Specification

**Date:** 2026-07-06
**Status:** Active
**ID:** DA-001
**Related:** [Service Locator](../framework/service-locator.spec.md), [Entity Lifecycle](../framework/entity-lifecycle.spec.md)
**Implements:** `pkg/dao/generic.go`, `plugins/*/dao.go`

---

## Purpose

Define the Data Access Object (DAO) pattern used for all database operations, ensuring consistent GORM usage, query building, and session management.

## Requirements

### Requirement: Entity DAO Interface

Each entity DAO SHALL implement CRUD operations: `Get`, `Create`, `Replace`, `Delete`, `FindByIDs`, and `All`.

#### Scenario: Standard CRUD operations
- GIVEN a `DinosaurDao` implementation
- THEN the following methods SHALL exist:
  - `Get(ctx, id) (*Dinosaur, error)` — retrieve by primary key
  - `Create(ctx, dinosaur) (*Dinosaur, error)` — insert new record
  - `Replace(ctx, dinosaur) (*Dinosaur, error)` — update existing record
  - `Delete(ctx, id) error` — soft-delete by ID
  - `FindByIDs(ctx, ids) (DinosaurList, error)` — batch retrieve by IDs
  - `All(ctx) (DinosaurList, error)` — retrieve all records

### Requirement: Session Factory Pattern

All DAO methods SHALL obtain a GORM session via `(*sessionFactory).New(ctx)` to ensure proper transaction propagation.

#### Scenario: Transaction context propagation
- GIVEN a request context containing a GORM transaction (set by middleware)
- WHEN a DAO method calls `(*sessionFactory).New(ctx)`
- THEN the returned `*gorm.DB` SHALL use the existing transaction
- AND if no transaction exists in context, a new session SHALL be created

#### Scenario: Request rollback undoes all DAO writes
- GIVEN a request that made several DAO writes through `(*sessionFactory).New(ctx)`
- WHEN `db.MarkForRollback(ctx, err)` is called and the request resolves
- THEN none of those writes SHALL be persisted

#### Scenario: HTTP error response rolls back the request
- GIVEN an HTTP request that made DAO writes inside the request transaction
- WHEN the handler responds with a 4xx or 5xx status
- THEN the transaction middleware SHALL mark the transaction for rollback
- AND none of those writes SHALL be persisted

#### Scenario: gRPC error rolls back the request
- GIVEN a unary gRPC call that made DAO writes inside the request transaction
- WHEN the handler returns a non-nil error
- THEN the transaction interceptor SHALL mark the transaction for rollback
- AND none of those writes SHALL be persisted

#### Scenario: Panic rolls back the request
- GIVEN an HTTP request or unary gRPC call that made DAO writes inside the request transaction
- WHEN the handler panics
- THEN the transaction SHALL be rolled back, not committed
- AND the panic SHALL continue to propagate to outer recovery handlers

#### Scenario: Advisory lock inside a request transaction
- GIVEN a request context containing a transaction
- WHEN a service takes an advisory lock with that context
- THEN the lock SHALL be taken inside the request transaction
- AND it SHALL stay held until the request transaction commits or rolls back

### Requirement: Generic DAO for Search

The `GenericDao` SHALL provide composable query building for list/search operations.

#### Scenario: Composable query
- GIVEN a search request with filters, sorting, and pagination
- WHEN the generic DAO is used:
  1. `GetInstanceDao(ctx, model)` creates a scoped DAO
  2. `Where(condition)` adds filter clauses
  3. `OrderBy(field)` adds sorting
  4. `Joins(sql)` adds table joins
  5. `Preload(relation)` eager-loads associations
  6. `Count(model, &total) error` gets total count before pagination and returns any query error
  7. `Fetch(offset, limit, &results)` retrieves the page
- THEN each method SHALL chain onto the GORM session without side effects on previous calls

### Requirement: List Ordering Is Checked Against Known Fields

The generic list service SHALL accept an `orderBy` term only when it names a sortable field of the listed resource, and the generic DAO SHALL never insert an order term into SQL as raw text.

#### Scenario: Valid orderBy terms
- GIVEN a list of a model whose table is `dinosaurs`
- WHEN `orderBy` holds `species`, `species DESC`, or `dinosaurs.id asc`
- THEN each term SHALL be accepted and normalized to `<field> asc|desc`
- AND any whitespace SHALL separate the field from the direction

#### Scenario: Unknown or malformed orderBy terms
- GIVEN a list request
- WHEN an `orderBy` term is not `<field> [asc|desc]`, its field is not a column of the model's GORM schema or a name registered with `services.RegisterOrderByFields`, it is qualified by a table other than the model's own, or it is in `SearchDisallowedFields`
- THEN the request SHALL fail with 400 Bad Request before any SQL runs
- AND the error reason SHALL NOT repeat the caller's input unless it is a plain identifier

#### Scenario: Extra sortable names
- GIVEN a plugin whose custom `GenericDao.OrderBy` maps a name that is not a column (for example `created_by`) to a join
- WHEN it calls `services.RegisterOrderByFields("<Kind>", "created_by")` at start-up
- THEN `orderBy=created_by` SHALL be accepted for that resource only

#### Scenario: DAO quotes order columns
- GIVEN `GenericDao.OrderBy("dinosaurs.species desc")`
- THEN the generated SQL SHALL be `ORDER BY "dinosaurs"."species" DESC`
- AND a term in any other form SHALL NOT be added to the query; it SHALL record an error so the next `Count` or `Fetch` fails

### Requirement: Table Relation Extraction

The `GenericDao` SHALL support extracting GORM model relationships for dynamic join construction.

#### Scenario: Relationship discovery
- GIVEN a model with a `belongs_to` relationship to another table
- WHEN `GetTableRelation(fieldName)` is called
- THEN it SHALL return a `TableRelation` with `TableName`, `ColumnName`, `ForeignTableName`, `ForeignColumnName`
- AND only `belongs_to` and `has_many` relationship types SHALL be supported

### Requirement: Mock DAO for Testing

Each entity SHALL have a mock DAO implementation in `plugins/{kind}/mock_dao.go` for unit testing.

#### Scenario: Mock DAO usage
- GIVEN a unit test for the Widget service
- WHEN the mock DAO is configured with expected returns
- THEN the service SHALL use the mock without database access
- AND the mock SHALL implement the same interface as the real DAO

### Requirement: Error Handling

DAO methods SHALL return raw GORM/database errors, including `Count`. Error translation to `ServiceError` types SHALL occur in the service layer, which SHALL NOT silently swallow a failed query.

#### Scenario: Record not found
- GIVEN a `Get` call for a non-existent ID
- WHEN GORM returns `gorm.ErrRecordNotFound`
- THEN the DAO SHALL propagate this error to the caller
- AND the service layer SHALL translate it to `errors.NotFound`

#### Scenario: Count failure surfaces its root cause
- GIVEN a generic list request whose `Count` query fails (e.g. an unknown search column)
- WHEN the DAO executes the COUNT
- THEN `Count` SHALL return the database error rather than discarding it
- AND the service layer SHALL surface it in the returned `ServiceError` and the server log rather than swallowing it
- AND the database error text SHALL NOT be sent to the client (see the error-handling standard, "Server errors carry only their code's default reason")
- AND a later statement SHALL NOT mask the root cause with "current transaction is aborted" (SQLSTATE 25P02)

## Design Decisions

| Decision | Rationale |
|----------|-----------|
| DAO returns raw errors (not ServiceError) | Keeps DAO layer database-focused; service layer handles business error translation |
| Session factory pointer (`*db.SessionFactory`) | Allows late initialization during environment setup |
| Generic DAO for search queries | Avoids duplicating pagination/filtering logic across entity DAOs |
| `Count` preserves WHERE and JOIN clauses | Accurate total count for paginated responses |
| `Count` returns its query error | A failing COUNT aborts the request transaction; surfacing the error exposes the real root cause instead of a downstream SQLSTATE 25P02 |
| `orderBy` allow-list from the GORM schema | A deny list fails open: every name not listed reached `ORDER BY` as raw SQL. The schema already knows the real columns |
| Separate `mock_dao.go` per plugin | Co-located with real DAO; easy to discover and maintain |
