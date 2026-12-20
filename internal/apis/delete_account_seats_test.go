package apis_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/types"
)

func TestApi_DeleteAccount_FreesTeamSeats(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	routes := []struct {
		name string
		call func(t *testing.T, api *apis.TestApi, user, admin *models.User) *httptest.ResponseRecorder
	}{
		{"delete own account", func(t *testing.T, api *apis.TestApi, user, _ *models.User) *httptest.ResponseRecorder {
			return api.TestApi.Delete("/auth/me", core.CreateTokenHeader(t, api.App, user.Email))
		}},
		{"admin deletes account", func(t *testing.T, api *apis.TestApi, user, admin *models.User) *httptest.ResponseRecorder {
			return api.TestApi.Delete(fmt.Sprintf("/admin/users/%s", user.ID), core.CreateTokenHeader(t, api.App, admin.Email))
		}},
	}
	for _, route := range routes {
		for _, stripeFails := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, stripe fails: %t", route.name, stripeFails), func(t *testing.T) {
				testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
					api := apis.SetupApi(t, ctx, db)
					app := api.App
					core.CreateProductsAndPrices(t, app)
					admin := core.CreateUserWithOptions(t, app, core.UserWithEmail("admin@example.com"), core.UserWithPermission(shared.PermissionNameAdmin))
					user := core.CreateUserWithOptions(t, app, core.UserWithVerifiedNow(), core.UserWithEmail(randomEmail()))
					// Two paid teams, and more teams than one page of members.
					teamIDs := make([]uuid.UUID, 0, 12)
					for i := range 12 {
						owner := CreateTeamAndOwner(t, app)
						core.CreateTeamMemberWithOptions(t, app, owner.Team.ID, user.User.ID, core.TeamWithBilling(false), core.TeamWithRole(models.TeamMemberRoleMember))
						teamIDs = append(teamIDs, owner.Team.ID)
						if i < 2 {
							CreateTeamSubscription(t, app, owner, core.SubscriptionWithQuantity(2),
								core.SubscriptionWithID(fmt.Sprintf("sub_%d", i)), core.SubscriptionWithItemID(fmt.Sprintf("item_%d", i)))
						}
					}
					sent := map[string]int64{}
					core.ExtractTestPaymentClient(t, app).UpdateItemQuantityFunc = func(_ context.Context, itemId string, count int64, _ models.StripeSubscriptionStatus) (*stripe.SubscriptionItem, error) {
						if stripeFails {
							return nil, errors.New("stripe unavailable")
						}
						sent[itemId] = count
						return nil, nil
					}

					resp := route.call(t, api, &user.User, &admin.User)

					members, err := app.Adapter().TeamMember().CountTeamMembers(ctx, &stores.TeamMemberFilter{
						TeamIds: teamIDs,
						Active:  types.OptionalParam[bool]{IsSet: true, Value: true},
					})
					require.NoError(t, err)
					found, err := app.Adapter().User().FindUserByID(ctx, user.User.ID)
					require.NoError(t, err)
					assert.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
					assert.Empty(t, sent, "stripe is called by the job, not by the request")
					runTeamSeatsJobs(t, app)
					stripeFails = false
					runTeamSeatsJobs(t, app)
					assert.Equal(t, map[string]int64{"item_0": 1, "item_1": 1}, sent)
					assert.Equal(t, int64(12), members)
					assert.Nil(t, found)
				})
			})
		}
	}
}
