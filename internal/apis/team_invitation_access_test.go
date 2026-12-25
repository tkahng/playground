package apis_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
)

func withTeamApi(t *testing.T, fn func(testApi *apis.TestApi, owner *models.TeamInfoModel)) {
	t.Helper()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		fn(testApi, CreateTeamAndOwner(t, testApi.App))
	})
}

func inviteToTeam(t *testing.T, app *core.BaseApp, owner *models.TeamInfoModel, email string) *models.TeamInvitation {
	t.Helper()
	err := app.TeamInvitation().CreateInvitation(t.Context(), owner.Team.ID, owner.User.ID, email, models.TeamMemberRoleMember, true)
	require.NoError(t, err)
	invitation, err := app.Adapter().TeamInvitation().FindPendingInvitation(t.Context(), owner.Team.ID, email)
	require.NoError(t, err)
	require.NotNil(t, invitation)
	return invitation
}

func TestApi_Invitations_InvitedUser(t *testing.T) {
	const email = "invited@example.com"
	tests := []struct {
		name         string
		verified     bool
		expired      bool
		listStatus   int
		acceptStatus int
	}{
		{name: "verified email", verified: true, listStatus: http.StatusOK, acceptStatus: http.StatusNoContent},
		{name: "unverified email", listStatus: http.StatusForbidden, acceptStatus: http.StatusForbidden},
		{name: "expired invitation", verified: true, expired: true, listStatus: http.StatusOK, acceptStatus: http.StatusGone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withTeamApi(t, func(testApi *apis.TestApi, owner *models.TeamInfoModel) {
				app := testApi.App
				invitation := inviteToTeam(t, app, owner, email)
				if tt.expired {
					invitation.ExpiresAt = time.Now().Add(-time.Hour)
					require.NoError(t, app.Adapter().TeamInvitation().UpdateInvitation(t.Context(), invitation))
				}
				options := []core.UserOptionFunc{core.UserWithEmail(email)}
				if tt.verified {
					options = append(options, core.UserWithVerifiedNow())
				}
				user := core.CreateUserWithOptions(t, app, options...)
				header := core.CreateTokenHeader(t, app, email)

				list := testApi.TestApi.Get("/team-invitations", header)
				assert.Equal(t, tt.listStatus, list.Code, list.Body.String())
				assert.Equal(t, tt.listStatus == http.StatusOK, strings.Contains(list.Body.String(), invitation.Token))

				accept := testApi.TestApi.Post("/team-invitations/accept", header, apis.CheckValidInvitationDto{Token: invitation.Token})
				assert.Equal(t, tt.acceptStatus, accept.Code, accept.Body.String())

				member, err := app.Adapter().TeamMember().FindTeamMember(t.Context(), &stores.TeamMemberFilter{
					TeamIds: []uuid.UUID{owner.Team.ID},
					UserIds: []uuid.UUID{user.User.ID},
				})
				require.NoError(t, err)
				assert.Equal(t, tt.acceptStatus == http.StatusNoContent, member != nil)
			})
		})
	}
}

func TestApi_FindInvitations_ByRole(t *testing.T) {
	withTeamApi(t, func(testApi *apis.TestApi, owner *models.TeamInfoModel) {
		app := testApi.App
		invitation := inviteToTeam(t, app, owner, "invited@example.com")
		url := fmt.Sprintf("/teams/%s/invitations", owner.Team.ID)

		res := testApi.TestApi.Get(url, core.CreateTokenHeader(t, app, owner.User.Email))
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		assert.Contains(t, res.Body.String(), invitation.Email)
		assert.NotContains(t, res.Body.String(), invitation.Token)
		assert.NotContains(t, res.Body.String(), `"token"`)

		for _, role := range []models.TeamMemberRole{models.TeamMemberRoleMember, models.TeamMemberRoleGuest} {
			email := string(role) + "@example.com"
			user := core.CreateUserWithOptions(t, app, core.UserWithEmail(email), core.UserWithVerifiedNow())
			_, err := app.Adapter().TeamMember().CreateTeamMember(t.Context(), &models.TeamMember{
				TeamID: owner.Team.ID, UserID: &user.User.ID, Role: role, Active: true,
			})
			require.NoError(t, err)
			res := testApi.TestApi.Get(url, core.CreateTokenHeader(t, app, email))
			assert.Equal(t, http.StatusForbidden, res.Code, role)
		}
	})
}

func TestApi_GetTeam_RequiresMembership(t *testing.T) {
	withTeamApi(t, func(testApi *apis.TestApi, owner *models.TeamInfoModel) {
		other := CreateTeamAndOwner(t, testApi.App)
		url := fmt.Sprintf("/teams/%s", owner.Team.ID)

		res := testApi.TestApi.Get(url, core.CreateTokenHeader(t, testApi.App, owner.User.Email))
		assert.Equal(t, http.StatusOK, res.Code, res.Body.String())
		res = testApi.TestApi.Get(url, core.CreateTokenHeader(t, testApi.App, other.User.Email))
		assert.Equal(t, http.StatusForbidden, res.Code, res.Body.String())
	})
}

func TestApi_SSETicket_OnlyOpensNotificationStream(t *testing.T) {
	withTeamApi(t, func(testApi *apis.TestApi, owner *models.TeamInfoModel) {
		ticket := testApi.App.SseTickets().Issue(owner.User.ID, owner.Member.ID)

		for _, url := range []string{"/auth/me", fmt.Sprintf("/team-members/%s/notifications", owner.Member.ID)} {
			res := testApi.TestApi.Get(url + "?ticket=" + ticket)
			assert.Equal(t, http.StatusUnauthorized, res.Code, url)
		}

		// The stream stays open, so use a removed member: the ticket is accepted
		// (no 401), then the membership check refuses it.
		owner.Member.Active = false
		_, err := testApi.App.Adapter().TeamMember().UpdateTeamMember(t.Context(), &owner.Member)
		require.NoError(t, err)
		player := core.MustCreatePlayerWithOptions(t, testApi.App, core.WithPlayerRegistered(true))
		res := testApi.TestApi.Get(fmt.Sprintf("/players/%s/sse?ticket=%s", player.ID, ticket))
		assert.Equal(t, http.StatusUnauthorized, res.Code, "a team ticket must not open a player stream: %s", res.Body.String())

		res = testApi.TestApi.Get(fmt.Sprintf("/team-members/%s/sse?ticket=%s", owner.Member.ID, ticket))
		assert.Equal(t, http.StatusForbidden, res.Code, res.Body.String())
	})
}

type failingTransport struct{}

func (failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("internal detail")
}

func TestApi_CreateProjectWithAi_HidesProviderError(t *testing.T) {
	withTeamApi(t, func(testApi *apis.TestApi, owner *models.TeamInfoModel) {
		original := http.DefaultTransport
		http.DefaultTransport = failingTransport{}
		t.Cleanup(func() { http.DefaultTransport = original })
		testApi.Cfg.GoogleGeminiApiKey = "test-key"

		res := testApi.TestApi.Post(
			fmt.Sprintf("/teams/%s/task-projects/ai", owner.Team.ID),
			core.CreateTokenHeader(t, testApi.App, owner.User.Email),
			map[string]any{"input": "plan a launch"},
		)
		assert.Equal(t, http.StatusBadGateway, res.Code, res.Body.String())
		assert.NotContains(t, res.Body.String(), "internal detail")
		_ = test.MustUnMarshal[map[string]any](t, res.Body.Bytes())
	})
}

func TestApi_Invitations_ExpectedFailures(t *testing.T) {
	const email = "invited@example.com"
	tests := []struct {
		name    string
		expire  bool
		token   string
		method  string
		path    string
		status  int
		message string
	}{
		{name: "check unknown token", token: "unknown", method: http.MethodPost, path: "/team-invitations/check", status: http.StatusNotFound, message: "invitation not found"},
		{name: "get unknown token", token: "unknown", method: http.MethodGet, path: "/team-invitations/token/unknown", status: http.StatusNotFound, message: "invitation not found"},
		{name: "check expired invitation", expire: true, method: http.MethodPost, path: "/team-invitations/check", status: http.StatusGone, message: "invitation is expired"},
		{name: "get expired invitation", expire: true, method: http.MethodGet, path: "/team-invitations/token/", status: http.StatusGone, message: "invitation is expired"},
		{name: "decline unknown token", token: "unknown", method: http.MethodPost, path: "/team-invitations/decline", status: http.StatusNotFound, message: "invitation not found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withTeamApi(t, func(testApi *apis.TestApi, owner *models.TeamInfoModel) {
				app := testApi.App
				invitation := inviteToTeam(t, app, owner, email)
				if tt.expire {
					invitation.ExpiresAt = time.Now().Add(-time.Hour)
					require.NoError(t, app.Adapter().TeamInvitation().UpdateInvitation(t.Context(), invitation))
				}
				token := tt.token
				if token == "" {
					token = invitation.Token
				}
				core.CreateUserWithOptions(t, app, core.UserWithEmail(email), core.UserWithVerifiedNow())
				header := core.CreateTokenHeader(t, app, email)

				var res *httptest.ResponseRecorder
				if tt.method == http.MethodGet {
					path := tt.path
					if strings.HasSuffix(path, "/") {
						path += token
					}
					res = testApi.TestApi.Get(path, header)
				} else {
					res = testApi.TestApi.Post(tt.path, header, apis.CheckValidInvitationDto{Token: token})
				}
				assert.Equal(t, tt.status, res.Code, res.Body.String())
				assert.Contains(t, res.Body.String(), tt.message)
			})
		})
	}
}
