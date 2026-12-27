package apis_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
)

// Access tokens expire every few minutes and the UI renews them, so an expired one is normal.
// The request is refused, but it isn't logged as an error, which would hide real problems.
//
// Not parallel: captureLogs replaces the logger of the whole test binary.
func TestExpiredAccessToken(t *testing.T) {
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App)

		// With a negative lifetime, the token has already expired when it is issued.
		testApi.Cfg.AccessToken.Duration = -60
		tokens, err := testApi.App.Auth().GenerateAuthTokens(ctx, user.User.Email)
		require.NoError(t, err)

		// From here on, everything the app logs goes to logs.
		logs := captureLogs(t)

		// An expired token is refused without an error in the log.
		res := testApi.TestApi.Get("/auth/me", "Authorization: Bearer "+tokens.Tokens.AccessToken)
		assert.Equal(t, http.StatusUnauthorized, res.Code)
		assert.NotContains(t, logs.String(), "level=ERROR")

		// A token that can't be read is still logged as an error. This also proves that logs
		// receives errors, so the check above can't pass just because nothing was captured.
		res = testApi.TestApi.Get("/auth/me", "Authorization: Bearer not-a-token")
		assert.Equal(t, http.StatusUnauthorized, res.Code)
		assert.Contains(t, logs.String(), "level=ERROR")
	})
}
