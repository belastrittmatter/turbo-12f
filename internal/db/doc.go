// Package db is the factory's only durable store: Neon Postgres, reached over Neon's HTTPS SQL API with
// the standard library alone (no Postgres driver). Every request is stateless; a Batch is one transaction.
//
// Reads go through Query and QueryRow, which retry on a transient failure. Writes go through Exec, which
// never retries, unless the statement is declared idempotent (Idem, or Stmt.Idempotent). A retry after a
// lost response could otherwise apply a write twice.
//
// The connection string comes from DATABASE_URL (the pooled endpoint) and is required: see FromEnv.
// Parameters are never logged, and the connection string never appears in an error.
package db
