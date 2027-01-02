package apis_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/auth"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/database/repository"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/types"
)

// Capital letters in an email make no difference: a person has one account, and reaches it
// however they type their email.
func TestEmailCapitals_OneAccount(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		signUp := func(email string) int {
			return testApi.TestApi.Post("/auth/signup", map[string]string{"email": email, "password": "Password123!", "name": "Name"}).Code
		}

		// Someone signs up with capitals. The email is saved without them.
		require.Equal(t, http.StatusOK, signUp("Name@Example.com"))
		user := repository.MustFindOneCtx(t, ctx, repository.User, db, nil)
		require.Equal(t, "name@example.com", user.Email)

		// They can sign in either way.
		for _, email := range []string{"name@example.com", "Name@Example.com"} {
			assert.Equal(t, http.StatusOK, postSignin(testApi, email, "Password123!").Code, email)
		}

		// Signing up again with other capitals is refused.
		assert.Equal(t, http.StatusConflict, signUp("NAME@example.com"))

		// Asking for a new password sends them an email. Sign-up already queued one for the code.
		mails := &map[string]any{"kind": map[string]any{"_eq": "otp_email"}}
		before := repository.MustCountAllCtx(t, ctx, repository.Job, db, mails)
		testApi.TestApi.Post("/auth/request-password-reset", apis.RequestPasswordResetInput{Email: "NAME@example.com"})
		assert.Equal(t, before+1, repository.MustCountAllCtx(t, ctx, repository.Job, db, mails))

		// Signing in with Google, which reports the email with capitals, opens the same account.
		tokens, err := testApi.App.Auth().OAuth2Signin(ctx, &auth.OAuth2SigninInput{
			Email:             "Name@Example.com",
			EmailVerifiedAt:   types.Pointer(time.Now()),
			Provider:          models.ProvidersGoogle,
			ProviderAccountID: "google-id",
		})
		require.NoError(t, err)
		assert.Equal(t, user.ID, tokens.User.ID)
		assert.Equal(t, int64(1), repository.MustCountAllCtx(t, ctx, repository.User, db, nil))
	})
}

// Someone invited with capitals in their email gets one invitation, and can accept it.
func TestEmailCapitals_Invitation(t *testing.T) {
	withTeamApi(t, func(testApi *apis.TestApi, owner *models.TeamInfoModel) {
		app := testApi.App
		user := core.CreateUserWithOptions(t, app, core.UserWithEmail("invited@example.com"), core.UserWithVerifiedNow())

		// Inviting them again with other capitals renews the same invitation.
		first := inviteToTeam(t, app, owner, "Invited@Example.com")
		second := inviteToTeam(t, app, owner, "INVITED@example.com")
		assert.Equal(t, first.ID, second.ID)

		header := core.CreateTokenHeader(t, app, user.User.Email)
		accept := testApi.TestApi.Post("/team-invitations/accept", header, apis.CheckValidInvitationDto{Token: second.Token})

		require.Equal(t, http.StatusNoContent, accept.Code, accept.Body.String())
		member, err := app.Adapter().TeamMember().FindTeamMember(t.Context(), &stores.TeamMemberFilter{
			TeamIds: []uuid.UUID{owner.Team.ID},
			UserIds: []uuid.UUID{user.User.ID},
		})
		require.NoError(t, err)
		assert.NotNil(t, member)
	})
}

// An admin who only changes the capitals of an email doesn't change the account, so the person
// stays signed in.
func TestEmailCapitals_AdminEdit(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		app := apis.SetupApi(t, ctx, db).App
		user := core.CreateUserWithOptions(t, app, core.UserWithEmail("name@example.com")).User
		_, refreshToken := core.CreateAccessHeaderAndRefreshToken(t, app, user.Email)

		user.Email = "Name@Example.com"
		require.NoError(t, app.User().UpdateUser(ctx, &user))

		saved, err := app.Adapter().User().FindUserByID(ctx, user.ID)
		require.NoError(t, err)
		assert.Equal(t, "name@example.com", saved.Email)
		assert.NoError(t, app.Token().CheckToken(ctx, refreshToken, models.TokenTypesRefreshToken))
	})
}
