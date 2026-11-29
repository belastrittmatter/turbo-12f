// Package pgwire is a minimal PostgreSQL v3 wire-protocol client, standard library only. It exists for the local
// test shim (cmd/t12-neon-local) that stands in for Neon's HTTPS SQL endpoint; production never links it.
//
// It speaks the extended query protocol with text-format parameters and text-format results, so a value is
// exactly the text Postgres prints (bytea as "\x…" hex, jsonb as JSON text, arrays as array literals) and the
// caller decides what to do with it. Authentication is trust, cleartext, md5 and SCRAM-SHA-256 (no channel
// binding). There is no TLS: dial a unix socket or a loopback address. Notices and parameter status messages are
// ignored. A Conn is not safe for concurrent use.
package pgwire
