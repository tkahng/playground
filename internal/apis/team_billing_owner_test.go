package apis_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
)

// TestApi_TeamKeepsItsBillingOwner covers every route that can take the billing
// owner away from a team. Each one must fail until billing access is reassigned.
func TestApi_TeamKeepsItsBillingOwner(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	type fixture struct {
		api                  *apis.TestApi
		billing, other       *models.TeamInfoModel
		billingAuth, othAuth string
		adminAuth            string
	}
	routes := []struct {
		name string
		call func(t *testing.T, f fixture) *httptest.ResponseRecorder
	}{
		{"change role", func(t *testing.T, f fixture) *httptest.ResponseRecorder {
			return f.api.TestApi.Put(fmt.Sprintf("/team-members/%s", f.billing.Member.ID), f.othAuth, apis.UpdateTeamMemberDto{Role: apis.TeamMemberRoleMember})
		}},
		{"remove", func(t *testing.T, f fixture) *httptest.ResponseRecorder {
			return f.api.TestApi.Delete(fmt.Sprintf("/team-members/%s", f.billing.Member.ID), f.othAuth)
		}},
		{"leave", func(t *testing.T, f fixture) *httptest.ResponseRecorder {
			return f.api.TestApi.Delete(fmt.Sprintf("/team/%s/leave", f.billing.Team.ID), f.billingAuth)
		}},
		{"delete own account", func(t *testing.T, f fixture) *httptest.ResponseRecorder {
			return f.api.TestApi.Delete("/auth/me", f.billingAuth)
		}},
		{"admin deletes account", func(t *testing.T, f fixture) *httptest.ResponseRecorder {
			return f.api.TestApi.Delete(fmt.Sprintf("/admin/users/%s", f.billing.User.ID), f.adminAuth)
		}},
	}
	for _, route := range routes {
		t.Run(route.name, func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				testApi := apis.SetupApi(t, ctx, db)
				app := testApi.App
				admin := core.CreateUserWithOptions(t, app, core.UserWithEmail("admin@example.com"), core.UserWithPermission(shared.PermissionNameAdmin))
				billing := CreateTeamAndOwner(t, app)
				other := CreateTeamMember(t, app, &billing.Team, core.TeamWithRole(models.TeamMemberRoleOwner), core.TeamWithBilling(false))
				f := fixture{
					api: testApi, billing: billing, other: other,
					billingAuth: core.CreateTokenHeader(t, app, billing.User.Email),
					othAuth:     core.CreateTokenHeader(t, app, other.User.Email),
					adminAuth:   core.CreateTokenHeader(t, app, admin.User.Email),
				}

				resp := route.call(t, f)
				assert.Equal(t, http.StatusBadRequest, resp.Code, resp.Body.String())
				assert.Contains(t, resp.Body.String(), "reassign billing access")
				member, err := app.Adapter().TeamMember().FindTeamMember(ctx, &stores.TeamMemberFilter{Ids: []uuid.UUID{billing.Member.ID}})
				require.NoError(t, err)
				require.NotNil(t, member)
				assert.True(t, member.Active)
				assert.True(t, member.HasBillingAccess)
				assert.Equal(t, models.TeamMemberRoleOwner, member.Role)
				assert.Equal(t, &billing.User.ID, member.UserID)

				resp = testApi.TestApi.Put(fmt.Sprintf("/team-members/%s/reassign-billing-access", other.Member.ID), f.billingAuth)
				require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
				resp = route.call(t, f)
				assert.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
			})
		})
	}
}

// A sole owner has nobody to reassign billing to, so deleting the team must free them.
func TestApi_SoleBillingOwner_CanDeleteTeamThenAccount(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		owner := CreateTeamAndOwner(t, testApi.App)
		auth := core.CreateTokenHeader(t, testApi.App, owner.User.Email)

		assert.Equal(t, http.StatusBadRequest, testApi.TestApi.Delete("/auth/me", auth).Code)
		resp := testApi.TestApi.Delete(fmt.Sprintf("/teams/%s", owner.Team.ID), auth)
		require.Less(t, resp.Code, 300, resp.Body.String())
		resp = testApi.TestApi.Delete("/auth/me", auth)
		assert.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
	})
}

// A member who was demoted before this rule existed may still carry the billing flag.
// They can't reassign it, so it must not trap them in the team.
func TestApi_BillingFlagOnNonOwner_DoesNotBlockLeaving(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		owner := CreateTeamAndOwner(t, testApi.App)
		member := CreateTeamMember(t, testApi.App, &owner.Team, core.TeamWithRole(models.TeamMemberRoleMember), core.TeamWithBilling(true))
		auth := core.CreateTokenHeader(t, testApi.App, member.User.Email)

		resp := testApi.TestApi.Delete(fmt.Sprintf("/team/%s/leave", owner.Team.ID), auth)
		assert.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
	})
}
