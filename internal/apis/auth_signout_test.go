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

// Signing out ends one session. The user's other devices stay signed in.
func TestApi_Signout(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		signOut := func(token string) int {
			return testApi.TestApi.Post("/auth/signout", apis.SignoutDto{RefreshToken: token}).Code
		}

		// One user with two sessions.
		email := core.CreateUserWithOptions(t, testApi.App).User.Email
		tokens, err := testApi.App.Auth().GenerateAuthTokens(ctx, email)
		require.NoError(t, err)
		other, err := testApi.App.Auth().GenerateAuthTokens(ctx, email)
		require.NoError(t, err)

		// The request has no access token, because that can be expired by the time someone
		// signs out.
		require.Equal(t, http.StatusNoContent, signOut(tokens.Tokens.RefreshToken))

		// Only the session that signed out is over.
		assert.Equal(t, http.StatusUnauthorized, postRefreshToken(testApi, tokens.Tokens.RefreshToken).Code)
		assert.Equal(t, http.StatusOK, postRefreshToken(testApi, other.Tokens.RefreshToken).Code)

		// Signing out of a session that is already over is fine.
		assert.Equal(t, http.StatusNoContent, signOut(tokens.Tokens.RefreshToken))
	})
}
