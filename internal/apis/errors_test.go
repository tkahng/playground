package apis_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Handlers that build the response themselves must not expose the error either.
func TestHumaError_HidesDatabaseErrors(t *testing.T) {
	logs := captureLogs(t)
	err := huma.Error500InternalServerError("error listing tasks", &pgconn.PgError{Code: "42P01", Message: "secret_table"})
	body, marshalErr := json.Marshal(err)
	require.NoError(t, marshalErr)
	assert.Contains(t, string(body), "error listing tasks")
	assert.NotContains(t, string(body), "secret_table")
	assert.Contains(t, logs.String(), "internal error hidden from response")
	assert.Contains(t, logs.String(), "secret_table", "the log must keep the cause")
}

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logs
}
