package apis_test

import (
	"encoding/json"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Handlers that build the response themselves must not expose the error either.
func TestHumaError_HidesDatabaseErrors(t *testing.T) {
	err := huma.Error500InternalServerError("error listing tasks", &pgconn.PgError{Code: "42P01", Message: "secret_table"})
	body, marshalErr := json.Marshal(err)
	require.NoError(t, marshalErr)
	assert.Contains(t, string(body), "error listing tasks")
	assert.NotContains(t, string(body), "secret_table")
}
