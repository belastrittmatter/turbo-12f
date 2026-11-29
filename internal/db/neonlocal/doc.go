// Package neonlocal serves Neon's SQL-over-HTTP endpoint (POST /sql) on top of an ordinary local PostgreSQL, so the
// factory's tests can run against a database on the developer's machine while production keeps talking to Neon.
//
// It reproduces the parts of the protocol internal/db depends on: a single query ({"query","params"}) or a batch
// ({"queries":[…]}) that runs as one transaction with the Neon-Batch-* options; the Neon-Connection-String header
// choosing user, password, database and options; Neon-Raw-Text-Output and Neon-Array-Mode; and the response and
// error JSON (command, fields with dataTypeID, rowCount, rows; message, code, detail, …). It is a test double, not
// a proxy: it never connects anywhere but the one upstream address it was given, and refuses a connection string
// whose host is not the local machine so a production URL cannot be pointed at it by mistake.
package neonlocal
