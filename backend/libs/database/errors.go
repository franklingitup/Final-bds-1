package database

import (
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	apperrors "github.com/bdsplatform/platform/backend/libs/errors"
)

// Sentinel errors for repository operations.
var (
	// ErrNotFound indicates a resource was not found. It is deliberately an
	// *apperrors.Error (not a plain errors.New) so that repository code
	// which returns it directly — e.g. the common
	// "if tag.RowsAffected() == 0 { return ErrNotFound }" pattern used by
	// Delete methods across many services — still coerces to a 404 response
	// at the HTTP boundary (middleware.coerce -> apperrors.From) instead of
	// silently falling through to a 500. Previously, because this was a
	// plain stdlib error, apperrors.From(err) had no typed Code to find and
	// defaulted every such "not found" Delete to CodeInternal (500); e.g.
	// DELETE .../credentials/{id} on an already-deleted or nonexistent
	// credential returned 500 instead of 404. errors.Is/errors.As still
	// work correctly against this value (no caller compares by identity
	// via ==, and *apperrors.Error has no custom Is method, so the default
	// pointer-equality behavior of errors.Is applies).
	ErrNotFound = apperrors.NotFound("resource not found")
	// ErrConcurrentModification indicates an optimistic locking conflict.
	ErrConcurrentModification = errors.New("database: concurrent modification detected")
)

// PostgreSQL SQLSTATE codes handled by MapError.
const (
	sqlStateUniqueViolation     = "23505"
	sqlStateForeignKeyViolation = "23503"
	sqlStateNotNullViolation    = "23502"
	sqlStateCheckViolation      = "23514"
)

// MapError translates low-level pgx/PostgreSQL errors into the platform's typed
// application errors so handlers return consistent codes. Unrecognized errors
// are returned unchanged (callers may wrap them as INTERNAL via libs/errors).
func MapError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return apperrors.NotFound("resource not found")
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case sqlStateUniqueViolation:
			return apperrors.Conflict("resource already exists")
		case sqlStateForeignKeyViolation:
			return apperrors.Validation("referenced resource does not exist")
		case sqlStateNotNullViolation:
			return apperrors.Validation("a required field is missing")
		case sqlStateCheckViolation:
			return apperrors.Validation("a value violates a database constraint")
		}
	}
	return err
}

// IsNotFound reports whether err represents a missing row.
func IsNotFound(err error) bool {
	if errors.Is(err, pgx.ErrNoRows) {
		return true
	}
	return apperrors.From(err).Code == apperrors.CodeNotFound
}
