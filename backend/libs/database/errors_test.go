package database

import (
	stderrors "errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	apperrors "github.com/bdsplatform/platform/backend/libs/errors"
)

func TestMapError_NoRows(t *testing.T) {
	err := MapError(pgx.ErrNoRows)
	if apperrors.From(err).Code != apperrors.CodeNotFound {
		t.Errorf("expected NOT_FOUND, got %v", err)
	}
}

func TestMapError_PgErrors(t *testing.T) {
	cases := map[string]apperrors.Code{
		sqlStateUniqueViolation:     apperrors.CodeConflict,
		sqlStateForeignKeyViolation: apperrors.CodeValidationFailed,
		sqlStateNotNullViolation:    apperrors.CodeValidationFailed,
		sqlStateCheckViolation:      apperrors.CodeValidationFailed,
	}
	for code, want := range cases {
		err := MapError(&pgconn.PgError{Code: code})
		if got := apperrors.From(err).Code; got != want {
			t.Errorf("code %s mapped to %s, want %s", code, got, want)
		}
	}
}

func TestMapError_Passthrough(t *testing.T) {
	sentinel := stderrors.New("boom")
	if got := MapError(sentinel); !stderrors.Is(got, sentinel) {
		t.Errorf("unrecognized error should pass through, got %v", got)
	}
	if MapError(nil) != nil {
		t.Error("nil should map to nil")
	}
}

// TestErrNotFound_CoercesTo404 guards the regression found via smoke
// testing where DELETE on an already-deleted / nonexistent credential
// returned 500 instead of 404: repository Delete methods across many
// services return the shared database.ErrNotFound sentinel directly (not
// through MapError), so that sentinel itself must already be a typed
// apperrors.Error with Code NOT_FOUND, not a plain errors.New value.
func TestErrNotFound_CoercesTo404(t *testing.T) {
	got := apperrors.From(ErrNotFound)
	if got.Code != apperrors.CodeNotFound {
		t.Fatalf("database.ErrNotFound must coerce to apperrors.CodeNotFound, got %v", got.Code)
	}
	if got.HTTPStatus() != 404 {
		t.Fatalf("database.ErrNotFound must map to HTTP 404, got %d", got.HTTPStatus())
	}
	// A repository function that returns the sentinel directly (the common
	// pattern used by Delete methods) must still be detected by IsNotFound
	// and must still satisfy errors.Is against the shared sentinel value.
	fn := func() error { return ErrNotFound }
	if !IsNotFound(fn()) {
		t.Fatal("a function returning the shared ErrNotFound sentinel directly must be detected by IsNotFound")
	}
	if !stderrors.Is(fn(), ErrNotFound) {
		t.Fatal("errors.Is against the shared ErrNotFound sentinel must still succeed")
	}
}

func TestIsNotFound(t *testing.T) {
	if !IsNotFound(pgx.ErrNoRows) {
		t.Error("pgx.ErrNoRows should be NotFound")
	}
	if !IsNotFound(apperrors.NotFound("x")) {
		t.Error("apperrors.NotFound should be NotFound")
	}
	if IsNotFound(apperrors.Conflict("x")) {
		t.Error("conflict is not NotFound")
	}
}
