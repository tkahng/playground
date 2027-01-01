package apis_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/security"
)

// The UI signs the user out when a renewal returns 401, and tries again after any other
// error. So these tests check the exact status: 401 only when the session is really over.

// signIn creates a user and returns the refresh token of a new session.
func signIn(t *testing.T, ctx context.Context, testApi *apis.TestApi) string {
	t.Helper()
	user := core.CreateUserWithOptions(t, testApi.App)
	tokens, err := testApi.App.Auth().GenerateAuthTokens(ctx, user.User.Email)
	require.NoError(t, err)
	return tokens.Tokens.RefreshToken
}

// postRefreshToken asks the API for new tokens, as the UI does to renew a session.
func postRefreshToken(testApi *apis.TestApi, token string) *httptest.ResponseRecorder {
	return testApi.TestApi.Post("/auth/refresh-token", apis.RefreshTokenInput{RefreshToken: token})
}

// A renewal returns a new pair of tokens, and both of them work.
func TestRefreshToken_ReturnsWorkingTokens(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		token := signIn(t, ctx, testApi)

		res := postRefreshToken(testApi, token)

		require.Equal(t, http.StatusOK, res.Code)
		var renewed apis.ApiUserInfoTokens
		require.NoError(t, json.NewDecoder(res.Body).Decode(&renewed))
		assert.NotEqual(t, token, renewed.Tokens.RefreshToken, "the refresh token is replaced")

		// Use each new token once, to check that the server accepts it.
		me := testApi.TestApi.Get("/auth/me", "Authorization: Bearer "+renewed.Tokens.AccessToken)
		assert.Equal(t, http.StatusOK, me.Code, "the new access token works")
		assert.Equal(t, http.StatusOK, postRefreshToken(testApi, renewed.Tokens.RefreshToken).Code, "the new refresh token works")
	})
}

// A replaced token keeps working for 30 seconds. A page that is reloaded during a renewal
// never receives the new token, so it has to be able to use the old one again. Using it again
// adds no time, so a replaced token always stops working soon.
func TestRefreshToken_ReplacedTokenWorksBriefly(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		token := signIn(t, ctx, testApi)

		// The first renewal replaces the token and leaves it 30 seconds. The 5 seconds of
		// tolerance are for a slow test machine.
		require.Equal(t, http.StatusOK, postRefreshToken(testApi, token).Code)
		expiry := tokenExpiry(t, ctx, db, token)
		assert.WithinDuration(t, time.Now().Add(30*time.Second), expiry, 5*time.Second)

		// The second renewal, with the same token, works but doesn't move its expiry.
		require.Equal(t, http.StatusOK, postRefreshToken(testApi, token).Code)
		assert.Equal(t, expiry, tokenExpiry(t, ctx, db, token), "using it again adds no time")

		// Move the expiry into the past instead of waiting 30 seconds.
		_, err := db.Exec(ctx, "update auth.tokens set expires = now() - interval '1 minute' where token = $1", security.SHA256(token))
		require.NoError(t, err)
		assert.Equal(t, http.StatusUnauthorized, postRefreshToken(testApi, token).Code)
	})
}

// tokenExpiry reads when a token stops working. The API doesn't return this.
func tokenExpiry(t *testing.T, ctx context.Context, db database.Dbx, token string) time.Time {
	t.Helper()
	var expires time.Time
	require.NoError(t, db.QueryRow(ctx, "select expires from auth.tokens where token = $1", security.SHA256(token)).Scan(&expires))
	return expires
}

// A token that isn't in the database can never work again, so the session is over.
func TestRefreshToken_UnknownTokenIsRefused(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		token := signIn(t, ctx, testApi)

		// The token was valid until its row was deleted.
		_, err := db.Exec(ctx, "delete from auth.tokens where token = $1", security.SHA256(token))
		require.NoError(t, err)

		assert.Equal(t, http.StatusUnauthorized, postRefreshToken(testApi, token).Code)
		assert.Equal(t, http.StatusUnauthorized, postRefreshToken(testApi, "").Code, "an empty token is unknown too")
	})
}

// Tokens saved by an earlier version can lack their user. The email they contain isn't enough
// to renew a session.
func TestRefreshToken_WithoutUserIsRefused(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		token := signIn(t, ctx, testApi)

		_, err := db.Exec(ctx, "update auth.tokens set user_id = null where token = $1", security.SHA256(token))
		require.NoError(t, err)

		assert.Equal(t, http.StatusUnauthorized, postRefreshToken(testApi, token).Code)
	})
}

// If the new tokens can't be saved, the user must be able to try again with the token they
// have. So the server may not use up the old token before the new ones are saved.
func TestRefreshToken_FailedSaveKeepsTheToken(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	// A clone, because the failed insert would end the transaction that WithTx uses.
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		token := signIn(t, ctx, testApi)

		// While saving fails, the answer is a server error and not "signed out".
		testdb.FailInserts(t, db, "auth.tokens")
		assert.Equal(t, http.StatusInternalServerError, postRefreshToken(testApi, token).Code)

		// Once saving works again, the same token does too.
		_, err := db.Exec(ctx, "drop trigger fail_insert on auth.tokens")
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, postRefreshToken(testApi, token).Code)
	})
}

// If the token can't be looked up, the server doesn't know whether the session is over, so it
// must not answer 401.
func TestRefreshToken_DatabaseErrorIsAServerError(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	// A clone, because the failed query would end the transaction that WithTx uses.
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)

		// Without its table, every token lookup fails.
		_, err := db.Exec(ctx, "alter table auth.tokens rename to tokens_away")
		require.NoError(t, err)

		assert.Equal(t, http.StatusInternalServerError, postRefreshToken(testApi, "any").Code)
	})
}

// Each visitor can renew 30 times a minute. Everyone arrives through the same proxy, so the
// limit must count visitors and not connections, or some people couldn't renew their session.
func TestRefreshToken_LimitPerVisitor(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		const (
			visitor      = "198.51.100.1"
			otherVisitor = "198.51.100.2"
		)

		// An unknown token is enough: refused renewals count too, and only 429 matters here.
		renewAs := func(visitor string) int {
			r := httptest.NewRequest(http.MethodPost, "/auth/refresh-token", strings.NewReader(`{"refresh_token":"unknown"}`))
			r.Header.Set("Content-Type", "application/json")
			return sendAsVisitor(testApi, r, visitor)
		}

		for range 30 {
			assert.Equal(t, http.StatusUnauthorized, renewAs(visitor), "the first 30 renewals are answered")
		}
		assert.Equal(t, http.StatusTooManyRequests, renewAs(visitor), "renewal 31 is refused")

		// The limit is only for this visitor, and only for renewals.
		assert.Equal(t, http.StatusUnauthorized, renewAs(otherVisitor), "another visitor has a separate limit")
		assert.Equal(t, http.StatusUnauthorized, getAsVisitor(testApi, "/auth/me", visitor), "other requests are still answered")
	})
}
