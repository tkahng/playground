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
	"github.com/tkahng/playground/internal/auth"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/token"
	"github.com/tkahng/playground/internal/tools/mailer"
)

func TestApi_ResetPassword(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		userInfo := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword("Password123!"))
		var testMailer *mailer.TestMailer
		if m, ok := testApi.App.Mailer().(*mailer.TestMailer); ok {
			testMailer = m
		} else {
			t.Fatal("mailer is not a TestMailer")
		}
		tests := []apis.ApiScenario{
			{
				Name:           "Test reset password request success",
				Method:         http.MethodPost,
				URL:            "/auth/request-password-reset",
				ExpectedStatus: http.StatusNoContent,
				TestAppFactory: func(t testing.TB) *apis.TestApi {
					return testApi
				},
				BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
					dto := apis.RequestPasswordResetInput{
						Email: userInfo.User.Email,
					}
					data, err := json.Marshal(dto)
					if err != nil {
						t.Errorf("Error marshalling input: %v", err)
					}
					scenario.Body = strings.NewReader(string(data))
				},
				AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
					err := app.JobManager().PollOnce(ctx)
					if err != nil {
						t.Fatalf("Error polling job: %v", err)
					}
					var message *mailer.Message
					if len(testMailer.Messages) > 0 {
						message = testMailer.Messages[0]
						testMailer.Messages = nil
						testMailer.Wg = nil
					} else {
						t.Fatalf("No message found for user")
					}
					stoken, err := test.GetLinkParam(message.Body, "token")
					if err != nil {
						t.Fatalf("Error getting token from email: %v", err)
					}
					if stoken == "" {
						t.Fatalf("No token found in email. Body: %s", message.Body)
					}
					err = app.Auth().CheckPasswordResetToken(ctx, stoken)
					if err != nil {
						t.Fatalf("Error verifying token: %v, body: %s", err, message.Body)
					}
				},
			},
			{
				Name:           "Test reset password check success",
				Method:         http.MethodPost,
				URL:            "/auth/check-password-reset",
				ExpectedStatus: http.StatusNoContent,
				TestAppFactory: func(t testing.TB) *apis.TestApi {
					return testApi
				},
				BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
					checktoken, err := app.Token().GenerateToken(ctx, &token.GenerateTokenOptions{
						Email: userInfo.User.Email,
						Type:  models.TokenTypesPasswordResetToken,
					})
					if err != nil {
						t.Fatalf("Error getting token from email: %v", err)
					}
					dto := struct {
						Token string `json:"token"`
					}{
						Token: checktoken,
					}
					data, err := json.Marshal(dto)
					if err != nil {
						t.Fatalf("Error marshalling input: %v", err)
					}
					scenario.Body = strings.NewReader(string(data))
				},
				AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {

				},
			},
			{
				Name:           "Test reset password confirm success",
				Method:         http.MethodPost,
				URL:            "/auth/confirm-password-reset",
				ExpectedStatus: http.StatusNoContent,
				TestAppFactory: func(t testing.TB) *apis.TestApi {
					return testApi
				},
				BeforeTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario) {
					checktoken, err := app.Token().GenerateToken(ctx, &token.GenerateTokenOptions{
						Email: userInfo.User.Email,
						Type:  models.TokenTypesPasswordResetToken,
					})
					if err != nil {
						t.Fatalf("Error getting token from email: %v", err)
					}
					dto := apis.ConfirmPasswordResetInput{
						Token:           checktoken,
						Password:        "SomePassword123!",
						ConfirmPassword: "SomePassword123!",
					}
					data, err := json.Marshal(dto)
					if err != nil {
						t.Fatalf("Error marshalling input: %v", err)
					}
					scenario.Body = strings.NewReader(string(data))
				},
				AfterTestFunc: func(t testing.TB, app *core.BaseApp, scenario *apis.ApiScenario, res *httptest.ResponseRecorder) {
					authTokens, err := app.Auth().Signin(ctx, &auth.SigninInput{
						Email:    userInfo.User.Email,
						Password: "SomePassword123!",
					})
					if err != nil {
						t.Fatalf("Error authenticating user: %v", err)
					}
					if authTokens == nil {
						t.Fatalf("Error getting auth tokens")
					}
				},
			},
		}
		for _, tt := range tests {
			tt.Test(t)
		}
	})
}

// Asking for a reset gets the same answer for every address, so a typing mistake isn't an error.
// Only an account with a password gets an email, and never the super user.
func TestRequestPasswordReset_SameAnswerForEveryEmail(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	tests := []struct {
		name  string
		email string
		mails int
	}{
		{"account with a password", "password@example.com", 1},
		{"unknown email", "unknown@example.com", 0},
		{"Google account", "google@example.com", 0},
		{"no saved password", "none@example.com", 0},
		{"super user", shared.SuperUserEmail, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				testApi := apis.SetupApi(t, ctx, db)
				mails := core.ExtractTestMailer(t, testApi.App)

				// One user has a password, one only ever signed in with Google, and one has an
				// account for signing in with a password but none saved.
				core.CreateUserWithOptions(t, testApi.App,
					core.UserWithEmail("password@example.com"), core.UserWithPassword(currentPassword))
				core.CreateUserWithOptions(t, testApi.App,
					core.UserWithEmail("google@example.com"), core.UserWithProvider(models.ProvidersGoogle))
				core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail("none@example.com"))
				core.CreateUserWithOptions(t, testApi.App,
					core.UserWithEmail(shared.SuperUserEmail), core.UserWithPassword(currentPassword))

				res := testApi.TestApi.Post("/auth/request-password-reset", apis.RequestPasswordResetInput{Email: tt.email})

				assert.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
				assert.Empty(t, res.Body.String())

				// The email is sent by a job.
				require.NoError(t, testApi.App.JobManager().PollOnce(ctx))
				require.Len(t, mails.Messages, tt.mails)
				for _, mail := range mails.Messages {
					assert.Equal(t, tt.email, mail.To)
				}
			})
		})
	}
}

// If the email can't be queued, the person must learn that none is coming.
func TestRequestPasswordReset_FailedSaveIsAnError(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword))
		testdb.FailInserts(t, db, "app.jobs")

		res := testApi.TestApi.Post("/auth/request-password-reset", apis.RequestPasswordResetInput{Email: user.User.Email})

		assert.Equal(t, http.StatusInternalServerError, res.Code, res.Body.String())
	})
}
