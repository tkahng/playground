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
)

func TestApi_RefreshToken(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)

		userInfo := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword("Password123!"))

		tests := []apis.ApiScenario{
			{
				Name:           "Test refresh token success",
				Method:         http.MethodPost,
				URL:            "/auth/refresh-token",
				ExpectedStatus: http.StatusOK,
				TestAppFactory: func(t testing.TB) *apis.TestApi {
					return testApi
				},
				BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
					tokens, err := app.Auth().GenerateAuthTokens(ctx, userInfo.User.Email)
					if err != nil {
						t.Errorf("Error creating auth tokens: %v", err)
					}
					dto := apis.RefreshTokenInput{
						RefreshToken: tokens.Tokens.RefreshToken,
					}
					data, err := json.Marshal(dto)
					if err != nil {
						t.Errorf("Error marshalling input: %v", err)
					}
					scenario.Body = strings.NewReader(string(data))
				},
				AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
					var body apis.ApiOutput[*apis.ApiUserInfoTokens]
					err := json.NewDecoder(res.Body).Decode(&body)
					if err != nil {
						t.Errorf("Error decoding response: %v", err)
					}
					// tokens, err := app.Adapter().Token().GetToken(ctx, )
				},
			},
		}
		for _, tt := range tests {
			tt.Test(t)
		}
	})
}

func TestApi_RefreshToken_Rules(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)

	run := func(name string, fn func(t *testing.T, ctx context.Context, db database.Dbx, token string, refresh func() int)) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				testApi := apis.SetupApi(t, ctx, db)
				user := core.CreateUserWithOptions(t, testApi.App)
				tokens, err := testApi.App.Auth().GenerateAuthTokens(ctx, user.User.Email)
				require.NoError(t, err)
				token := tokens.Tokens.RefreshToken
				fn(t, ctx, db, token, func() int {
					return testApi.TestApi.Post("/auth/refresh-token", apis.RefreshTokenInput{RefreshToken: token}).Code
				})
			})
		})
	}

	run("a replaced token works for a short time, which reuse doesn't extend", func(t *testing.T, ctx context.Context, db database.Dbx, token string, refresh func() int) {
		expires := func() (at time.Time) {
			require.NoError(t, db.QueryRow(ctx, "select expires from auth.tokens where token = $1", token).Scan(&at))
			return at
		}
		require.Equal(t, http.StatusOK, refresh())
		first := expires()
		assert.WithinDuration(t, time.Now().Add(30*time.Second), first, 5*time.Second)
		require.Equal(t, http.StatusOK, refresh())
		assert.Equal(t, first, expires())

		_, err := db.Exec(ctx, "update auth.tokens set expires = now() - interval '1 minute' where token = $1", token)
		require.NoError(t, err)
		assert.Equal(t, http.StatusUnauthorized, refresh())
	})
	run("an unknown token is refused", func(t *testing.T, ctx context.Context, db database.Dbx, token string, refresh func() int) {
		_, err := db.Exec(ctx, "delete from auth.tokens")
		require.NoError(t, err)
		assert.Equal(t, http.StatusUnauthorized, refresh())
	})
	run("a deleted user is refused", func(t *testing.T, ctx context.Context, db database.Dbx, token string, refresh func() int) {
		_, err := db.Exec(ctx, "delete from auth.users")
		require.NoError(t, err)
		assert.Equal(t, http.StatusUnauthorized, refresh())
	})
	t.Run("a failed save is a server error and keeps the token", func(t *testing.T) {
		t.Parallel()
		testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
			testApi := apis.SetupApi(t, ctx, db)
			user := core.CreateUserWithOptions(t, testApi.App)
			tokens, err := testApi.App.Auth().GenerateAuthTokens(ctx, user.User.Email)
			require.NoError(t, err)
			input := apis.RefreshTokenInput{RefreshToken: tokens.Tokens.RefreshToken}

			testdb.FailInserts(t, db, "auth.tokens")
			assert.Equal(t, http.StatusInternalServerError, testApi.TestApi.Post("/auth/refresh-token", input).Code)

			_, err = db.Exec(ctx, "drop trigger fail_insert on auth.tokens")
			require.NoError(t, err)
			assert.Equal(t, http.StatusOK, testApi.TestApi.Post("/auth/refresh-token", input).Code)
		})
	})
	t.Run("a database error is a server error", func(t *testing.T) {
		t.Parallel()
		testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
			testApi := apis.SetupApi(t, ctx, db)
			_, err := db.Exec(ctx, "alter table auth.tokens rename to tokens_away")
			require.NoError(t, err)
			res := testApi.TestApi.Post("/auth/refresh-token", apis.RefreshTokenInput{RefreshToken: "any"})
			assert.Equal(t, http.StatusInternalServerError, res.Code)
		})
	})
}
