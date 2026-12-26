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

// Not parallel: captureLogs replaces the logger of the whole test binary.
func TestExpiredAccessToken(t *testing.T) {
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App)
		testApi.Cfg.AccessToken.Duration = -60
		tokens, err := testApi.App.Auth().GenerateAuthTokens(ctx, user.User.Email)
		require.NoError(t, err)

		logs := captureLogs(t)
		me := func(token string) int {
			return testApi.TestApi.Get("/auth/me", "Authorization: Bearer "+token).Code
		}
		assert.Equal(t, http.StatusUnauthorized, me(tokens.Tokens.AccessToken))
		assert.NotContains(t, logs.String(), "level=ERROR")

		assert.Equal(t, http.StatusUnauthorized, me("not-a-token"))
		assert.Contains(t, logs.String(), "level=ERROR", "other failures stay visible")
	})
}
