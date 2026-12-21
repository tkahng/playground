package http

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/httplog/v3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
)

func TestPublicError_ClientErrorsWithoutDatabaseErrors(t *testing.T) {
	pgErr := fmt.Errorf("create team: %w", fmt.Errorf("insert: %w", &pgconn.PgError{Code: "42P01", Message: "secret_table"}))
	connectErr := fmt.Errorf("connect: %w", &pgconn.ConnectError{})
	networkErr := fmt.Errorf("query: %w", &net.OpError{Op: "write", Net: "tcp", Err: errors.New("broken pipe")})
	scanErr := fmt.Errorf("query: %w", pgx.ScanArgError{ColumnIndex: 2, FieldName: "secret_column", Err: errors.New("null")})
	plain := errors.New("insufficient balance")
	detail := &huma.ErrorDetail{Message: "expected number >= 1"}

	status, msg, public := PublicError(context.Background(), http.StatusBadRequest, "bad", []error{pgErr, plain, nil, connectErr, detail})
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Equal(t, "bad", msg)
	assert.Equal(t, []error{plain, detail}, public)

	for _, err := range []error{pgErr, connectErr, networkErr, scanErr} {
		_, _, public = PublicError(context.Background(), http.StatusBadRequest, "bad", []error{err})
		assert.Empty(t, public, "%v", err)
	}
}

func TestPublicError_ServerErrors(t *testing.T) {
	cause := errors.New("secret text")
	tests := []struct {
		name       string
		status     int
		msg        string
		errs       []error
		wantStatus int
		wantMsg    string
	}{
		{"plain error", 500, "unexpected error occurred", []error{cause}, 500, "Something went wrong. Request ID: test-id"},
		{"own message", 502, "could not generate the project, please try again", []error{cause}, 502, "could not generate the project, please try again"},
		{"unique violation", 500, "x", []error{fmt.Errorf("a: %w", &pgconn.PgError{Code: "23505"})}, 409, "already exists"},
		{"lock timeout", 500, "x", []error{nil, fmt.Errorf("a: %w", &pgconn.PgError{Code: "55P03"})}, 503, "busy, try again"},
		{"unique violation in a 502", 502, "x", []error{&pgconn.PgError{Code: "23505"}}, 502, "x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), chimiddleware.RequestIDKey, "test-id")
			status, msg, public := PublicError(ctx, tt.status, tt.msg, tt.errs)
			assert.Equal(t, tt.wantStatus, status)
			assert.Equal(t, tt.wantMsg, msg)
			if status != http.StatusConflict {
				assert.Empty(t, public)
			}
		})
	}
}

func TestWriteErr_LogsCauseOnRequestLine(t *testing.T) {
	var logs bytes.Buffer
	logger := httplog.RequestLogger(slog.New(slog.NewTextHandler(&logs, nil)), &httplog.Options{Schema: httplog.SchemaOTEL})
	h := logger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		WriteErr(w, r, http.StatusInternalServerError, "error getting team", &pgconn.PgError{Code: "42P01", Message: "secret_table"}, errors.New("try again"))
	}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "error getting team")
	assert.NotContains(t, w.Body.String(), "try again")
	assert.NotContains(t, w.Body.String(), "secret_table")
	assert.NotContains(t, w.Body.String(), "SQLSTATE")
	assert.Contains(t, logs.String(), "secret_table", "the log must keep the cause")
	assert.Equal(t, 1, bytes.Count(logs.Bytes(), []byte("\n")), logs.String())
}
