package apis_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/token"
)

func TestApi_Auth_ExpectedFailures(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	tests := []struct {
		name    string
		send    func(t *testing.T, testApi *apis.TestApi) *httptest.ResponseRecorder
		status  int
		message string
	}{
		{
			name: "change password with a wrong current password",
			send: func(t *testing.T, testApi *apis.TestApi) *httptest.ResponseRecorder {
				user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword("Password123!"), core.UserWithVerifiedNow())
				return testApi.TestApi.Post("/auth/password-reset",
					core.CreateTokenHeader(t, testApi.App, user.User.Email),
					apis.PasswordResetInput{PreviousPassword: "Wrong123!", NewPassword: "Password456!"},
				)
			},
			status:  http.StatusBadRequest,
			message: "password is incorrect",
		},
		{
			name: "verify an email that is already verified",
			send: func(t *testing.T, testApi *apis.TestApi) *httptest.ResponseRecorder {
				user := core.CreateUserWithOptions(t, testApi.App, core.UserWithVerifiedNow())
				value, err := testApi.App.Token().GenerateToken(t.Context(), &token.GenerateTokenOptions{
					Email: user.User.Email,
					Type:  models.TokenTypesVerificationToken,
				})
				require.NoError(t, err)
				return testApi.TestApi.Get("/auth/verify?type=verification_token&token=" + value)
			},
			status:  http.StatusConflict,
			message: "user email already verified",
		},
		{
			name: "confirm a password reset with an empty token",
			send: func(t *testing.T, testApi *apis.TestApi) *httptest.ResponseRecorder {
				return testApi.TestApi.Post("/auth/confirm-password-reset",
					apis.ConfirmPasswordResetInput{Password: "Password456!", ConfirmPassword: "Password456!"})
			},
			status:  http.StatusBadRequest,
			message: "token to validate is empty",
		},
		{
			name: "confirm a password reset with an unknown token",
			send: func(t *testing.T, testApi *apis.TestApi) *httptest.ResponseRecorder {
				return testApi.TestApi.Post("/auth/confirm-password-reset",
					apis.ConfirmPasswordResetInput{Token: "unknown", Password: "Password456!", ConfirmPassword: "Password456!"})
			},
			status:  http.StatusNotFound,
			message: "token not found",
		},
		{
			name: "verify an email with an unknown token",
			send: func(t *testing.T, testApi *apis.TestApi) *httptest.ResponseRecorder {
				return testApi.TestApi.Post("/auth/confirm-verification", apis.EmailVerificationPostInput{Token: "unknown"})
			},
			status:  http.StatusNotFound,
			message: "token not found",
		},
		{
			name: "change password without signing in",
			send: func(t *testing.T, testApi *apis.TestApi) *httptest.ResponseRecorder {
				return testApi.TestApi.Post("/auth/password-reset",
					apis.PasswordResetInput{PreviousPassword: "Password123!", NewPassword: "Password456!"})
			},
			status:  http.StatusNotFound,
			message: "User not found",
		},
		{
			name: "check an unknown password reset token",
			send: func(t *testing.T, testApi *apis.TestApi) *httptest.ResponseRecorder {
				return testApi.TestApi.Post("/auth/check-password-reset", map[string]string{"token": "unknown"})
			},
			status:  http.StatusNotFound,
			message: "token not found",
		},
		{
			name: "authorization url for a provider that is not set up",
			send: func(t *testing.T, testApi *apis.TestApi) *httptest.ResponseRecorder {
				return testApi.TestApi.Post("/auth/authorization-url", map[string]string{"provider": "github"})
			},
			status:  http.StatusBadRequest,
			message: "provider github not found",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				testApi := apis.SetupApi(t, ctx, db)

				resp := tt.send(t, testApi)

				assert.Equal(t, tt.status, resp.Code, resp.Body.String())
				assert.Contains(t, resp.Body.String(), tt.message)
			})
		})
	}
}
