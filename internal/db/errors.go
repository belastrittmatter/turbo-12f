package db

import (
	"errors"
	"fmt"
	"strings"
)

// Sentinels for errors.Is.
var (
	// ErrNotFound: a query that must return a row returned none.
	ErrNotFound = errors.New("db: not found")
	// ErrUnique: a unique or primary-key constraint was violated (SQLSTATE 23505).
	ErrUnique = errors.New("db: unique violation")
	// ErrForeignKey: a foreign-key constraint was violated (23503).
	ErrForeignKey = errors.New("db: foreign key violation")
	// ErrSerialization: the transaction lost a serialization race or deadlocked (40001, 40P01).
	ErrSerialization = errors.New("db: serialization failure")
	// ErrTransient: the database could not be reached or answered 5xx; the call may succeed later.
	ErrTransient = errors.New("db: transient failure")
	// ErrQuota: Neon refuses the project because its plan's monthly limits are spent; nothing succeeds until they
	// reset or the plan is upgraded, so it is never retried.
	ErrQuota = errors.New("db: plan quota exceeded")
)

// Error is a failure reported by the database or its HTTP proxy.
type Error struct {
	Status     int // HTTP status
	Code       string
	Message    string
	Detail     string
	Hint       string
	Constraint string
	Table      string
	Column     string
	Retryable  bool // the proxy's own "neon:retryable" flag
}

func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString("db: ")
	b.WriteString(e.Message)
	if e.Code != "" {
		fmt.Fprintf(&b, " (SQLSTATE %s)", e.Code)
	}
	if e.Constraint != "" {
		fmt.Fprintf(&b, " constraint %s", e.Constraint)
	}
	if e.Detail != "" {
		b.WriteString(": ")
		b.WriteString(e.Detail)
	}
	if e.quota() {
		b.WriteString(" (the database's plan quota for the month is used up: nothing is saved until it resets or the plan is raised)")
	}
	return b.String()
}

// Is maps SQLSTATE classes onto the package sentinels.
func (e *Error) Is(target error) bool {
	switch target {
	case ErrUnique:
		return e.Code == "23505"
	case ErrForeignKey:
		return e.Code == "23503"
	case ErrSerialization:
		return e.Code == "40001" || e.Code == "40P01"
	case ErrTransient:
		return e.transient()
	case ErrQuota:
		return e.quota()
	}
	return false
}

func (e *Error) transient() bool {
	if e.quota() {
		return false
	}
	if e.Status >= 500 || e.Status == 429 || e.Retryable {
		return true
	}
	switch e.Code {
	case "40001", "40P01", "53300", "57P01", "57P02", "57P03":
		return true
	}
	return strings.HasPrefix(e.Code, "08")
}

// quota is Neon refusing every connection because the plan's monthly limits are spent. Retrying cannot help.
func (e *Error) quota() bool {
	return strings.Contains(e.Message, "exceeded the quota")
}

// transportError is a network failure: the request may or may not have reached the database.
type transportError struct{ err error }

func (e *transportError) Error() string        { return "db: " + e.err.Error() }
func (e *transportError) Unwrap() error        { return e.err }
func (e *transportError) Is(target error) bool { return target == ErrTransient }

// IsUnique reports a unique violation, optionally on one named constraint.
func IsUnique(err error, constraint string) bool {
	var e *Error
	if !errors.As(err, &e) || e.Code != "23505" {
		return false
	}
	return constraint == "" || e.Constraint == constraint
}
