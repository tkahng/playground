package apis_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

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
	"github.com/tkahng/playground/internal/tools/types"
)

// A new password cancels the reset links that were sent before it, however it is set. Links
// that were sent to other people keep working.

// confirmPasswordReset sets a new password as the page behind a reset link does.
func confirmPasswordReset(testApi *apis.TestApi, link, password string) *httptest.ResponseRecorder {
	return testApi.TestApi.Post("/auth/confirm-password-reset",
		apis.ConfirmPasswordResetInput{Token: link, Password: password, ConfirmPassword: password})
}

// The link in a reset email sets a new password, once. The value that the database holds for it
// is not a link.
func TestConfirmPasswordReset_WithTheEmailedLink(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword))

		// Ask for a link. A job sends the email.
		res := testApi.TestApi.Post("/auth/request-password-reset", apis.RequestPasswordResetInput{Email: user.User.Email})
		require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
		require.NoError(t, testApi.App.JobManager().PollOnce(ctx))
		mails := core.ExtractTestMailer(t, testApi.App).Messages
		require.Len(t, mails, 1)
		link, err := test.GetLinkParam(mails[0].Body, "token")
		require.NoError(t, err)

		// The saved value is refused.
		var saved string
		require.NoError(t, db.QueryRow(ctx, "select token from auth.tokens where type = 'password_reset_token'").Scan(&saved))
		assert.Equal(t, http.StatusNotFound, confirmPasswordReset(testApi, saved, "FromTheTable1!").Code)

		// The link works the first time only.
		assert.Equal(t, http.StatusNoContent, confirmPasswordReset(testApi, link, newPassword).Code)
		assert.Equal(t, http.StatusNotFound, confirmPasswordReset(testApi, link, "SecondTime1!").Code)
		assert.Equal(t, http.StatusOK, postSignin(testApi, user.User.Email, newPassword).Code)
	})
}

// Changing the password in the settings cancels only the user's own links.
func TestChangePassword_CancelsResetLinks(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword), core.UserWithVerifiedNow())
		header := core.CreateTokenHeader(t, testApi.App, user.User.Email)
		link := passwordResetToken(t, ctx, testApi, user.User.Email)

		// Someone else has asked for a link too.
		other := core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail("else@example.com"), core.UserWithPassword(currentPassword))
		otherLink := passwordResetToken(t, ctx, testApi, other.User.Email)

		require.Equal(t, http.StatusOK, changePassword(testApi, header, currentPassword).Code)

		// The link is refused, and the password from the settings stays.
		assert.Equal(t, http.StatusNotFound, confirmPasswordReset(testApi, link, "FromTheLink1!").Code)
		assert.Equal(t, http.StatusOK, postSignin(testApi, user.User.Email, newPassword).Code)

		assert.Equal(t, http.StatusNoContent, confirmPasswordReset(testApi, otherLink, newPassword).Code, "someone else's link")
	})
}

// A person can ask for several links. Using one of them cancels the others.
func TestConfirmPasswordReset_CancelsOtherResetLinks(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword))
		first := passwordResetToken(t, ctx, testApi, user.User.Email)
		second := passwordResetToken(t, ctx, testApi, user.User.Email)

		require.Equal(t, http.StatusNoContent, confirmPasswordReset(testApi, second, newPassword).Code)

		assert.Equal(t, http.StatusNotFound, confirmPasswordReset(testApi, first, "FromTheLink1!").Code)
		assert.Equal(t, http.StatusOK, postSignin(testApi, user.User.Email, newPassword).Code)
	})
}

// A password set by an admin cancels the user's links.
func TestAdminUsersUpdatePassword_CancelsResetLinks(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		admin := core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail("admin@example.com"), core.UserWithPermission(shared.PermissionNameAdmin))
		header := core.CreateTokenHeader(t, testApi.App, admin.User.Email)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword))
		link := passwordResetToken(t, ctx, testApi, user.User.Email)

		res := testApi.TestApi.Put("/admin/users/"+user.User.ID.String()+"/password", header,
			apis.UpdateUserPasswordInput{Password: newPassword})

		require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
		assert.Equal(t, http.StatusNotFound, confirmPasswordReset(testApi, link, "FromTheLink1!").Code)
	})
}

// The first sign-in with a provider replaces the password of an account that was never verified.
// That cancels earlier links as well. The email about it brings a new one, which works.
func TestOAuth2Signin_ReplacedPasswordCancelsResetLinks(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		mails := core.ExtractTestMailer(t, testApi.App)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword))
		earlier := passwordResetToken(t, ctx, testApi, user.User.Email)

		_, err := testApi.App.Auth().OAuth2Signin(ctx, &auth.OAuth2SigninInput{
			Email:             user.User.Email,
			EmailVerifiedAt:   types.Pointer(time.Now()),
			Provider:          models.ProvidersGoogle,
			ProviderAccountID: "google-1",
		})
		require.NoError(t, err)

		assert.Equal(t, http.StatusNotFound, confirmPasswordReset(testApi, earlier, "FromTheLink1!").Code)

		// The email is sent by a job, after the password was replaced.
		require.NoError(t, testApi.App.JobManager().PollOnce(ctx))
		require.Len(t, mails.Messages, 1)
		link, err := test.GetLinkParam(mails.Messages[0].Body, "token")
		require.NoError(t, err)
		assert.Equal(t, http.StatusNoContent, confirmPasswordReset(testApi, link, newPassword).Code, "the new link")
	})
}

// A link can be used while a new password is being saved. It waits, and is then refused, so it
// doesn't replace the password that was just set.
func TestSetPassword_RefusesResetLinkThatWaited(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	// A clone, because the two requests need their own connections.
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword))
		link := passwordResetToken(t, ctx, testApi, user.User.Email)

		// The user is locked first, as every password change does. The link is used then, and
		// the new password is saved only once the link is waiting.
		confirmed := make(chan *httptest.ResponseRecorder, 1)
		require.NoError(t, testApi.App.Adapter().RunInTxCtx(ctx, func(txCtx context.Context) error {
			if _, err := testApi.App.Adapter().User().FindUserByIDForUpdate(txCtx, user.User.ID); err != nil {
				return err
			}
			go func() { confirmed <- confirmPasswordReset(testApi, link, "FromTheLink1!") }()
			assert.True(t, testdb.WaitUntilBlocked(t, db, 1), "the link waits")
			return testApi.App.Auth().SetPassword(txCtx, user.User.ID, newPassword)
		}))

		assert.Equal(t, http.StatusNotFound, (<-confirmed).Code)
		assert.Equal(t, http.StatusOK, postSignin(testApi, user.User.Email, newPassword).Code)
	})
}
