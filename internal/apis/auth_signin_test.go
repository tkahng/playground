package apis_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
)

func TestApi_SignIn(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)

		tests := []apis.ApiScenario{
			{
				Name:           "Test signin success",
				Method:         http.MethodPost,
				URL:            "/auth/signin",
				ExpectedStatus: http.StatusOK,
				TestAppFactory: func(t testing.TB) *apis.TestApi {
					return testApi
				},
				BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
					_ = core.CreateUserWithOptions(
						t,
						testApi.App,
						core.UserWithPassword("Password123!"),
						core.UserWithEmail("test@example.com"),
					)
					dto := apis.SigninDto{
						Email:    "test@example.com",
						Password: "Password123!",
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
				},
			},
		}
		for _, tt := range tests {
			tt.Test(t)
		}
	})
}

// Every failed sign-in gets the same answer, whatever was wrong.
func TestSignIn_FailuresGetTheSameAnswer(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)

		// One user has a password, one only ever signed in with Google, and one has an account
		// for signing in with a password but none saved.
		core.CreateUserWithOptions(t, testApi.App,
			core.UserWithEmail("password@example.com"), core.UserWithPassword("Password123!"))
		core.CreateUserWithOptions(t, testApi.App,
			core.UserWithEmail("google@example.com"), core.UserWithProvider(models.ProvidersGoogle))
		core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail("none@example.com"))

		tests := []struct {
			name  string
			email string
		}{
			{"wrong password", "password@example.com"},
			{"unknown email", "unknown@example.com"},
			{"Google account", "google@example.com"},
			{"no saved password", "none@example.com"},
		}
		for _, tt := range tests {
			res := postSignin(testApi, tt.email, "Wrong123!")

			// Compare the status and message. The rest of the body is the same for every error.
			var body struct {
				Detail string `json:"detail"`
			}
			require.NoError(t, json.NewDecoder(res.Body).Decode(&body), tt.name)
			assert.Equal(t, http.StatusUnauthorized, res.Code, tt.name)
			assert.Equal(t, "email or password is incorrect", body.Detail, tt.name)
		}
	})
}

// Some accounts have a password from before the minimum length. They must still be able to
// sign in, and to change it.
func TestSignIn_ShortPasswordStillWorks(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword("short"), core.UserWithVerifiedNow())

		assert.Equal(t, http.StatusOK, postSignin(testApi, user.User.Email, "short").Code)

		res := testApi.TestApi.Post("/auth/password-reset",
			core.CreateTokenHeader(t, testApi.App, user.User.Email),
			apis.PasswordResetInput{PreviousPassword: "short", NewPassword: "Password456!"})
		assert.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
	})
}
