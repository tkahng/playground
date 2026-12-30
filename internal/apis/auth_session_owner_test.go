package apis_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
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

// A session belongs to the user who opened it, and not to an email address. These tests renew
// a session after the address of its user changed.

const (
	firstEmail  = "first@example.com"
	secondEmail = "second@example.com"
)

// putUser changes the user as the admin page does.
func putUser(testApi *apis.TestApi, header string, id uuid.UUID, input apis.UserMutationInput) *httptest.ResponseRecorder {
	return testApi.TestApi.Put("/admin/users/"+id.String(), header, input)
}

// adminHeader creates an admin and returns the header that signs them in.
func adminHeader(t *testing.T, testApi *apis.TestApi) string {
	t.Helper()
	admin := core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail("admin@example.com"), core.UserWithPermission(shared.PermissionNameAdmin))
	return core.CreateTokenHeader(t, testApi.App, admin.User.Email)
}

// Both kinds of token name their user, so they never change to the next user of the address.
func TestSession_StaysWithItsUser(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail(firstEmail))
		header, session := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, firstEmail)

		// The user gets another address, and someone else takes the first one. Changed in the
		// database, because the admin route also ends the session.
		_, err := db.Exec(ctx, "update auth.users set email = $1 where id = $2", secondEmail, user.User.ID)
		require.NoError(t, err)
		core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail(firstEmail), core.UserWithProviderAccountId("next user"))

		// The access token contains the first address, and is refused.
		assert.Equal(t, http.StatusUnauthorized, testApi.TestApi.Get("/auth/me", header).Code)

		// Renewing continues the session of the same user.
		res := postRefreshToken(testApi, session)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		var renewed apis.ApiUserInfoTokens
		require.NoError(t, json.NewDecoder(res.Body).Decode(&renewed))
		assert.Equal(t, user.User.ID, renewed.User.ID)
	})
}

// A new address set by an admin signs the user out everywhere. Other changes don't.
func TestAdminUsersUpdate_NewEmailEndsSessions(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		admin := adminHeader(t, testApi)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail(firstEmail))
		_, session := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, firstEmail)
		someoneElse := core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail("else@example.com"))
		_, elseSession := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, someoneElse.User.Email)

		// A new name keeps the session.
		res := putUser(testApi, admin, user.User.ID, apis.UserMutationInput{Email: firstEmail, Name: types.Pointer("New name")})
		require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
		require.Equal(t, http.StatusOK, postRefreshToken(testApi, session).Code)

		// A new address ends it, and nobody else's.
		res = putUser(testApi, admin, user.User.ID, apis.UserMutationInput{Email: secondEmail})
		require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
		assert.Equal(t, http.StatusUnauthorized, postRefreshToken(testApi, session).Code)
		assert.Equal(t, http.StatusOK, postRefreshToken(testApi, elseSession).Code)
	})
}

// A renewal can arrive while a new address is being saved. It waits, and is then refused.
func TestUpdateUser_RefusesRenewalThatWaited(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	// A clone, because the two requests need their own connections.
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail(firstEmail))
		_, session := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, firstEmail)

		// The transaction commits only once the renewal is waiting for it.
		renewal := make(chan *httptest.ResponseRecorder, 1)
		require.NoError(t, testApi.App.Adapter().RunInTxCtx(ctx, func(txCtx context.Context) error {
			changed := user.User
			changed.Email = secondEmail
			if err := testApi.App.User().UpdateUser(txCtx, &changed); err != nil {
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

// Deleting a user ends their sessions, also when someone signs up with the same address later.
func TestDeleteUser_EndsSessions(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail(firstEmail))
		header, session := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, firstEmail)

		require.NoError(t, testApi.App.Deletion().DeleteUser(ctx, user.User.ID))
		core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail(firstEmail))

		assert.Equal(t, http.StatusUnauthorized, postRefreshToken(testApi, session).Code)
		assert.Equal(t, http.StatusUnauthorized, testApi.TestApi.Get("/auth/me", header).Code)
	})
}

// The first sign-in with Google or GitHub replaces the password of an account whose address
// was never verified. As with any new password, the earlier sessions end.
func TestOAuth2Signin_ReplacedPasswordEndsSessions(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail(firstEmail), core.UserWithPassword(currentPassword))
		_, earlier := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, firstEmail)

		signedIn, err := apis.OAuth2Signin(ctx, testApi.App, &auth.OAuth2SigninInput{
			Email:             firstEmail,
			EmailVerifiedAt:   types.Pointer(time.Now()),
			Provider:          models.ProvidersGoogle,
			ProviderAccountID: "google-account",
		})
		require.NoError(t, err)

		assert.Equal(t, http.StatusUnauthorized, postRefreshToken(testApi, earlier).Code, "the earlier session")
		assert.Equal(t, http.StatusOK, postRefreshToken(testApi, signedIn.Tokens.RefreshToken).Code, "the new session")
	})
}

// If the address is already verified, the password stays and so do the sessions.
func TestOAuth2Signin_VerifiedAccountKeepsSessions(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		core.CreateUserWithOptions(t, testApi.App, core.UserWithEmail(firstEmail), core.UserWithPassword(currentPassword), core.UserWithVerifiedNow())
		_, earlier := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, firstEmail)

		_, err := apis.OAuth2Signin(ctx, testApi.App, &auth.OAuth2SigninInput{
			Email:             firstEmail,
			EmailVerifiedAt:   types.Pointer(time.Now()),
			Provider:          models.ProvidersGoogle,
			ProviderAccountID: "google-account",
		})
		require.NoError(t, err)

		assert.Equal(t, http.StatusOK, postRefreshToken(testApi, earlier).Code)
	})
}
