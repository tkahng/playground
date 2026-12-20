package http

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
)

func TestWithoutDatabaseErrors(t *testing.T) {
	pgErr := fmt.Errorf("create team: %w", fmt.Errorf("insert: %w", &pgconn.PgError{Code: "42P01", Message: "secret_table"}))
	connectErr := fmt.Errorf("connect: %w", &pgconn.ConnectError{})
	networkErr := fmt.Errorf("query: %w", &net.OpError{Op: "write", Net: "tcp", Err: errors.New("broken pipe")})
	scanErr := fmt.Errorf("query: %w", pgx.ScanArgError{ColumnIndex: 2, FieldName: "secret_column", Err: errors.New("null")})
	plain := errors.New("insufficient balance")
	detail := &huma.ErrorDetail{Message: "expected number >= 1"}

	public, hidden := WithoutDatabaseErrors([]error{pgErr, plain, nil, connectErr, detail})
	assert.Equal(t, []error{plain, detail}, public)
	assert.True(t, hidden)

	for _, err := range []error{pgErr, connectErr, networkErr, scanErr} {
		public, hidden = WithoutDatabaseErrors([]error{err})
		assert.Empty(t, public, "%v", err)
		assert.True(t, hidden, "%v", err)
	}

	public, hidden = WithoutDatabaseErrors([]error{plain})
	assert.Equal(t, []error{plain}, public)
	assert.False(t, hidden)
}

func TestWriteErr_HidesDatabaseErrors(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/", nil)

	WriteErr(w, r, http.StatusInternalServerError, "error getting team", &pgconn.PgError{Code: "42P01", Message: "secret_table"}, errors.New("try again"))

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "error getting team")
	assert.Contains(t, w.Body.String(), "try again")
	assert.NotContains(t, w.Body.String(), "secret_table")
	assert.NotContains(t, w.Body.String(), "SQLSTATE")
	assert.Contains(t, logs.String(), "internal error hidden from response")
	assert.Contains(t, logs.String(), "secret_table", "the log must keep the cause")
}
