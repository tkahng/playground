package apis_test

import (
	"context"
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
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/token"
)

const (
	currentPassword = "Password123!"
	newPassword     = "Password456!"
)

// postSignin signs in with an email and password, as the sign-in page does.
func postSignin(testApi *apis.TestApi, email, password string) *httptest.ResponseRecorder {
	return testApi.TestApi.Post("/auth/signin", map[string]string{"email": email, "password": password})
}

// passwordResetToken returns the token that a password reset email would contain.
func passwordResetToken(t *testing.T, ctx context.Context, testApi *apis.TestApi, email string) string {
	t.Helper()
	value, err := testApi.App.Token().GenerateToken(ctx, &token.GenerateTokenOptions{
		Email: email,
		Type:  models.TokenTypesPasswordResetToken,
	})
	require.NoError(t, err)
	return value
}

// A new password has 8 to 100 characters, wherever it is set. A refused one changes nothing.
func TestPasswordLength(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	passwords := []struct {
		name     string
		password string
		accepted bool
	}{
		{"empty", "", false},
		{"7 characters", strings.Repeat("a", 7), false},
		{"8 characters", strings.Repeat("a", 8), true},
		{"100 characters", strings.Repeat("a", 100), true},
		{"101 characters", strings.Repeat("a", 101), false},
	}
	for _, tt := range passwords {
		t.Run("sign up/"+tt.name, func(t *testing.T) {
			t.Parallel()
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				testApi := apis.SetupApi(t, ctx, db)

				res := testApi.TestApi.Post("/auth/signup",
					apis.SignupInput{Email: "new@example.com", Password: apis.RequiredPasswordField(tt.password)})

				// The account exists only if the password was accepted.
				user, err := testApi.App.Adapter().User().FindUser(ctx, &stores.UserFilter{Emails: []string{"new@example.com"}})
				require.NoError(t, err)
				if tt.accepted {
					assert.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
					assert.NotNil(t, user)
				} else {
					assert.Equal(t, http.StatusUnprocessableEntity, res.Code, res.Body.String())
					assert.Nil(t, user)
				}
			})
		})

		t.Run("change password/"+tt.name, func(t *testing.T) {
			t.Parallel()
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				testApi := apis.SetupApi(t, ctx, db)
				user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword), core.UserWithVerifiedNow())

				res := testApi.TestApi.Post("/auth/password-reset",
					core.CreateTokenHeader(t, testApi.App, user.User.Email),
					map[string]string{"previous_password": currentPassword, "new_password": tt.password})

				// The answer to an accepted password contains new tokens.
				assertPasswordSet(t, testApi, res, http.StatusOK, user.User.Email, tt.password, tt.accepted)
			})
		})

		t.Run("confirm reset/"+tt.name, func(t *testing.T) {
			t.Parallel()
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				testApi := apis.SetupApi(t, ctx, db)
				user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword))

				res := testApi.TestApi.Post("/auth/confirm-password-reset", map[string]string{
					"token":            passwordResetToken(t, ctx, testApi, user.User.Email),
					"password":         tt.password,
					"confirm_password": tt.password,
				})

				assertPasswordSet(t, testApi, res, http.StatusNoContent, user.User.Email, tt.password, tt.accepted)
			})
		})
	}
}

// assertPasswordSet checks the answer to a password change, and that signing in works with the
// new password if it was accepted, and still with the current one if it was refused.
// acceptedStatus is what the route answers when it accepts the password.
func assertPasswordSet(t *testing.T, testApi *apis.TestApi, res *httptest.ResponseRecorder, acceptedStatus int, email, password string, accepted bool) {
	t.Helper()
	if accepted {
		assert.Equal(t, acceptedStatus, res.Code, res.Body.String())
		assert.Equal(t, http.StatusOK, postSignin(testApi, email, password).Code, "the new password works")
	} else {
		assert.Equal(t, http.StatusUnprocessableEntity, res.Code, res.Body.String())
		assert.Equal(t, http.StatusOK, postSignin(testApi, email, currentPassword).Code, "the current password still works")
	}
}

// The two passwords of a reset must be the same, or a typing mistake would lock the user out.
// The link in the email keeps working, so they can correct the mistake.
func TestConfirmPasswordReset_DifferentPasswords(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword))
		resetToken := passwordResetToken(t, ctx, testApi, user.User.Email)

		// The second password has a typing mistake.
		res := testApi.TestApi.Post("/auth/confirm-password-reset",
			apis.ConfirmPasswordResetInput{Token: resetToken, Password: newPassword, ConfirmPassword: newPassword + "x"})
		assert.Equal(t, http.StatusBadRequest, res.Code)
		assert.Contains(t, res.Body.String(), "passwords do not match")
		assert.Equal(t, http.StatusOK, postSignin(testApi, user.User.Email, currentPassword).Code, "nothing changed")

		// The same link works once the passwords match.
		res = testApi.TestApi.Post("/auth/confirm-password-reset",
			apis.ConfirmPasswordResetInput{Token: resetToken, Password: newPassword, ConfirmPassword: newPassword})
		assert.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
		assert.Equal(t, http.StatusOK, postSignin(testApi, user.User.Email, newPassword).Code)
	})
}

// Changing the password replaces it: the old one stops working.
func TestChangePassword_ReplacesTheOldPassword(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword), core.UserWithVerifiedNow())

		res := testApi.TestApi.Post("/auth/password-reset",
			core.CreateTokenHeader(t, testApi.App, user.User.Email),
			apis.PasswordResetInput{PreviousPassword: currentPassword, NewPassword: newPassword})

		assert.Equal(t, http.StatusOK, res.Code, res.Body.String())
		assert.Equal(t, http.StatusOK, postSignin(testApi, user.User.Email, newPassword).Code)
		assert.Equal(t, http.StatusUnauthorized, postSignin(testApi, user.User.Email, currentPassword).Code)
	})
}
