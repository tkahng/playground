package apis_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/token"
)

// A new password ends the sessions that were open before it. A session is over when its refresh
// token is refused, so these tests renew each session and check the status.

// changePassword changes the password as the settings page does.
func changePassword(testApi *apis.TestApi, header, previous string) *httptest.ResponseRecorder {
	return testApi.TestApi.Post("/auth/password-reset", header,
		apis.PasswordResetInput{PreviousPassword: previous, NewPassword: newPassword})
}

// Changing the password in the settings keeps only the device that did it signed in. It gets
// new tokens, and every token from before the change stops working.
func TestChangePassword_KeepsOnlyThisSession(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword), core.UserWithVerifiedNow())

		// The user is signed in on two devices, and has an email code that isn't a session.
		header, thisDevice := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, user.User.Email)
		_, otherDevice := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, user.User.Email)
		emailCode, err := testApi.App.Token().GenerateToken(ctx, &token.GenerateTokenOptions{
			Email: user.User.Email,
			Type:  models.TokenTypesVerificationToken,
		})
		require.NoError(t, err)

		// Someone else is signed in too.
		someoneElse := core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail("else@example.com"))
		_, elseDevice := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, someoneElse.User.Email)

		res := changePassword(testApi, header, currentPassword)

		// This device continues with the tokens in the answer.
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		var renewed apis.ApiUserInfoTokens
		require.NoError(t, json.NewDecoder(res.Body).Decode(&renewed))
		me := testApi.TestApi.Get("/auth/me", "Authorization: Bearer "+renewed.Tokens.AccessToken)
		assert.Equal(t, http.StatusOK, me.Code, "the new access token works")
		assert.Equal(t, http.StatusOK, postRefreshToken(testApi, renewed.Tokens.RefreshToken).Code, "the new refresh token works")

		// The tokens from before the change are refused.
		assert.Equal(t, http.StatusUnauthorized, postRefreshToken(testApi, otherDevice).Code, "the other device")
		assert.Equal(t, http.StatusUnauthorized, postRefreshToken(testApi, thisDevice).Code, "the replaced token")

		// Nothing else was deleted.
		assert.Equal(t, http.StatusOK, postRefreshToken(testApi, elseDevice).Code, "someone else's session")
		assert.NoError(t, testApi.App.Token().CheckToken(ctx, emailCode, models.TokenTypesVerificationToken), "the email code")
	})
}

// A wrong current password changes nothing, so it must not sign anyone out either.
func TestChangePassword_RefusedKeepsSessions(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword), core.UserWithVerifiedNow())
		header, session := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, user.User.Email)

		res := changePassword(testApi, header, "wrong password")

		assert.Equal(t, http.StatusBadRequest, res.Code, res.Body.String())
		assert.Equal(t, http.StatusOK, postRefreshToken(testApi, session).Code)
	})
}

// The password and the sessions change together. If the new tokens can't be saved, the user
// keeps the password and the sessions they had.
func TestChangePassword_FailedSaveChangesNothing(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	// A clone, because the failed insert would end the transaction that WithTx uses.
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword), core.UserWithVerifiedNow())
		header, session := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, user.User.Email)

		// Saving the new refresh token fails, after the password was updated.
		testdb.FailInserts(t, db, "auth.tokens")
		assert.Equal(t, http.StatusInternalServerError, changePassword(testApi, header, currentPassword).Code)

		// Once saving works again, everything is as before.
		_, err := db.Exec(ctx, "drop trigger fail_insert on auth.tokens")
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, postSignin(testApi, user.User.Email, currentPassword).Code)
		assert.Equal(t, http.StatusOK, postRefreshToken(testApi, session).Code)
	})
}

// A reset through the email link signs the user out everywhere. They sign in again with the
// new password.
func TestConfirmPasswordReset_EndsAllSessions(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword))
		_, session := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, user.User.Email)

		res := testApi.TestApi.Post("/auth/confirm-password-reset", apis.ConfirmPasswordResetInput{
			Token:           passwordResetToken(t, ctx, testApi, user.User.Email),
			Password:        newPassword,
			ConfirmPassword: newPassword,
		})

		require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
		assert.Equal(t, http.StatusUnauthorized, postRefreshToken(testApi, session).Code)
		assert.Equal(t, http.StatusOK, postSignin(testApi, user.User.Email, newPassword).Code)
	})
}

// A password set by an admin signs that user out everywhere, and not the admin.
func TestAdminUsersUpdatePassword_EndsAllSessions(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		admin := core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail("admin@example.com"), core.UserWithPermission(shared.PermissionNameAdmin))
		header, adminSession := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, admin.User.Email)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword))
		_, session := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, user.User.Email)

		res := testApi.TestApi.Put("/admin/users/"+user.User.ID.String()+"/password", header,
			apis.UpdateUserPasswordInput{Password: newPassword})

		require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
		assert.Equal(t, http.StatusUnauthorized, postRefreshToken(testApi, session).Code)
		assert.Equal(t, http.StatusOK, postRefreshToken(testApi, adminSession).Code)
		assert.Equal(t, http.StatusOK, postSignin(testApi, user.User.Email, newPassword).Code)
	})
}

// A renewal can arrive while a new password is being saved. It waits, and is then refused, so
// it can't turn a session from before the change into a new one.
func TestSetPassword_RefusesRenewalThatWaited(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	// A clone, because the two requests need their own connections.
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword))
		_, session := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, user.User.Email)

		// The renewal starts when the password is set but not committed yet. The transaction
		// commits only once the renewal is waiting for it.
		renewal := make(chan *httptest.ResponseRecorder, 1)
		require.NoError(t, testApi.App.Adapter().RunInTxCtx(ctx, func(txCtx context.Context) error {
			if err := testApi.App.Auth().SetPassword(txCtx, user.User.ID, newPassword); err != nil {
				return err
			}
			go func() { renewal <- postRefreshToken(testApi, session) }()
			assert.True(t, testdb.WaitUntilBlocked(t, db, 1), "the renewal waits")
			return nil
		}))

		assert.Equal(t, http.StatusUnauthorized, (<-renewal).Code)
		assert.Zero(t, countRefreshTokens(t, ctx, db), "the renewal left no token")
	})
}

// A new password can also arrive while a renewal is being saved. It waits, and then ends the
// session that the renewal just continued.
func TestSetPassword_EndsSessionRenewedMeanwhile(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	// A clone, because the two requests need their own connections.
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword))
		_, session := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, user.User.Email)

		// The password change starts when the renewal is done but not committed yet.
		var renewed *models.UserInfoTokens
		changed := make(chan error, 1)
		require.NoError(t, testApi.App.Adapter().RunInTxCtx(ctx, func(txCtx context.Context) error {
			var err error
			if renewed, err = testApi.App.Auth().RefreshToken(txCtx, session); err != nil {
				return err
			}
			go func() { changed <- testApi.App.Auth().SetPassword(ctx, user.User.ID, newPassword) }()
			assert.True(t, testdb.WaitUntilBlocked(t, db, 1), "the password change waits")
			return nil
		}))

		require.NoError(t, <-changed)
		assert.Equal(t, http.StatusUnauthorized, postRefreshToken(testApi, renewed.Tokens.RefreshToken).Code)
	})
}

// A sign-in can check the old password while a new one is being saved. It waits, and is then
// refused like any other wrong password, so no session from the old password is left.
func TestSetPassword_RefusesSigninThatWaited(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	// A clone, because the two requests need their own connections.
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword))

		// The sign-in starts when the password is set but not committed yet, so it still reads
		// the old one. The transaction commits only once the sign-in is waiting for it.
		signin := make(chan *httptest.ResponseRecorder, 1)
		require.NoError(t, testApi.App.Adapter().RunInTxCtx(ctx, func(txCtx context.Context) error {
			if err := testApi.App.Auth().SetPassword(txCtx, user.User.ID, newPassword); err != nil {
				return err
			}
			go func() { signin <- postSignin(testApi, user.User.Email, currentPassword) }()
			assert.True(t, testdb.WaitUntilBlocked(t, db, 1), "the sign-in waits")
			return nil
		}))

		// The answer is the one that every refused sign-in gets.
		res := <-signin
		assert.Equal(t, http.StatusUnauthorized, res.Code)
		assert.Contains(t, res.Body.String(), "email or password is incorrect")
		assert.Zero(t, countRefreshTokens(t, ctx, db), "the sign-in left no token")
	})
}

// A new email address ends the sessions too. A sign-in with the old address that waited for the
// change is refused, although the password is still the same.
func TestUpdateUser_RefusesSigninThatWaited(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	// A clone, because the two requests need their own connections.
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword))
		oldEmail := user.User.Email

		// The sign-in starts when the new address is saved but not committed yet.
		signin := make(chan *httptest.ResponseRecorder, 1)
		require.NoError(t, testApi.App.Adapter().RunInTxCtx(ctx, func(txCtx context.Context) error {
			changed := user.User
			changed.Email = "new@example.com"
			if err := testApi.App.User().UpdateUser(txCtx, &changed); err != nil {
				return err
			}
			go func() { signin <- postSignin(testApi, oldEmail, currentPassword) }()
			assert.True(t, testdb.WaitUntilBlocked(t, db, 1), "the sign-in waits")
			return nil
		}))

		assert.Equal(t, http.StatusUnauthorized, (<-signin).Code)
		assert.Zero(t, countRefreshTokens(t, ctx, db), "the sign-in left no token")
	})
}

// Two changes with the same current password can arrive together. Only the first one may
// succeed, because its new password is the current one when the second is checked.
func TestChangePassword_ChecksThePasswordAfterWaiting(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	// A clone, because the two requests need their own connections.
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithPassword(currentPassword), core.UserWithVerifiedNow())
		header := core.CreateTokenHeader(t, testApi.App, user.User.Email)

		// The second change starts when the first is done but not committed yet.
		const firstPassword = "FirstPassword1!"
		second := make(chan *httptest.ResponseRecorder, 1)
		require.NoError(t, testApi.App.Adapter().RunInTxCtx(ctx, func(txCtx context.Context) error {
			if _, err := testApi.App.Auth().UpdatePassword(txCtx, user.User.ID, currentPassword, firstPassword); err != nil {
				return err
			}
			go func() { second <- changePassword(testApi, header, currentPassword) }()
			assert.True(t, testdb.WaitUntilBlocked(t, db, 1), "the second change waits")
			return nil
		}))

		// The second change is refused, and the first password stays.
		assert.Equal(t, http.StatusBadRequest, (<-second).Code)
		assert.Equal(t, http.StatusOK, postSignin(testApi, user.User.Email, firstPassword).Code)
	})
}

// countRefreshTokens counts the refresh tokens of all users, also those no test has received.
func countRefreshTokens(t *testing.T, ctx context.Context, db database.Dbx) int {
	t.Helper()
	var count int
	require.NoError(t, db.QueryRow(ctx, "select count(*) from auth.tokens where type = 'refresh_token'").Scan(&count))
	return count
}
