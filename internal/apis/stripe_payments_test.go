package apis_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	stripe "github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
)

type teamBillingCase struct {
	name       string
	member     func(t testing.TB, app *core.BaseApp, owner *models.TeamInfoModel) *models.TeamInfoModel
	canBilling bool
}

func teamBillingCases() []teamBillingCase {
	withOptions := func(role models.TeamMemberRole, billing bool) func(testing.TB, *core.BaseApp, *models.TeamInfoModel) *models.TeamInfoModel {
		return func(t testing.TB, app *core.BaseApp, owner *models.TeamInfoModel) *models.TeamInfoModel {
			return CreateTeamMember(t, app, &owner.Team, core.TeamWithRole(role), core.TeamWithBilling(billing))
		}
	}
	return []teamBillingCase{
		{name: "plain member", member: withOptions(models.TeamMemberRoleMember, false)},
		{name: "member with billing access but no billing permission", member: withOptions(models.TeamMemberRoleMember, true)},
		{name: "owner without billing access", member: withOptions(models.TeamMemberRoleOwner, false)},
		{
			name: "billing owner",
			member: func(t testing.TB, app *core.BaseApp, owner *models.TeamInfoModel) *models.TeamInfoModel {
				return owner
			},
			canBilling: true,
		},
	}
}

func TestApi_TeamCheckoutSession_RequiresBillingAccess(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	for _, tt := range teamBillingCases() {
		t.Run(tt.name, func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				testApi := apis.SetupApi(t, ctx, db)
				client := core.ExtractTestPaymentClient(t, testApi.App)
				core.CreateProductsAndPrices(t, testApi.App)
				calls := 0
				client.CreateCheckoutSessionFunc = func(_ context.Context, customerId, _, priceId string, quantity int64, trialDays *int64) (*stripe.CheckoutSession, error) {
					calls++
					return &stripe.CheckoutSession{URL: "https://checkout.example/session"}, nil
				}
				owner := CreateTeamAndOwner(t, testApi.App)
				member := tt.member(t, testApi.App, owner)

				resp := testApi.TestApi.Post(
					fmt.Sprintf("/teams/%s/subscriptions/checkout-session", owner.Team.ID),
					core.CreateTokenHeader(t, testApi.App, member.User.Email),
					apis.StripePaymentPayload{PriceID: services.ProMonthlyPrice.ID},
				)

				if tt.canBilling {
					assert.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
					assert.Contains(t, resp.Body.String(), "https://checkout.example/session")
					assert.Equal(t, 1, calls)
					return
				}
				assert.Equal(t, http.StatusForbidden, resp.Code, resp.Body.String())
				assert.Zero(t, calls, "Stripe must not be called")
			})
		})
	}
}

func TestApi_TeamBillingPortal_RequiresBillingAccess(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	for _, tt := range teamBillingCases() {
		t.Run(tt.name, func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				testApi := apis.SetupApi(t, ctx, db)
				core.CreateProductsAndPrices(t, testApi.App)
				client := core.ExtractTestPaymentClient(t, testApi.App)
				client.ConfigFunc = func() *conf.StripeConfig {
					return &conf.StripeConfig{StripeAppUrl: "http://localhost"}
				}
				calls := 0
				client.CreatePortalConfigurationFunc = func(input ...*stripe.BillingPortalConfigurationFeaturesSubscriptionUpdateProductParams) (string, error) {
					calls++
					return "bpc_123", nil
				}
				client.CreateBillingPortalSessionFunc = func(customerId string, configurationId string, returnUrl string) (*stripe.BillingPortalSession, error) {
					calls++
					return &stripe.BillingPortalSession{URL: "https://billing.example/session"}, nil
				}
				owner := CreateTeamAndOwner(t, testApi.App)
				CreateTeamSubscription(t, testApi.App, owner)
				member := tt.member(t, testApi.App, owner)

				resp := testApi.TestApi.Post(
					fmt.Sprintf("/teams/%s/subscriptions/billing-portals", owner.Team.ID),
					core.CreateTokenHeader(t, testApi.App, member.User.Email),
				)

				if tt.canBilling {
					assert.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
					assert.Contains(t, resp.Body.String(), "https://billing.example/session")
					assert.Equal(t, 2, calls)
					return
				}
				assert.Equal(t, http.StatusForbidden, resp.Code, resp.Body.String())
				assert.Zero(t, calls, "Stripe must not be called")
			})
		})
	}
}

func TestApi_TeamActiveSubscription_AllowsEveryMember(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	for _, tt := range teamBillingCases() {
		t.Run(tt.name, func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				testApi := apis.SetupApi(t, ctx, db)
				core.CreateProductsAndPrices(t, testApi.App)
				owner := CreateTeamAndOwner(t, testApi.App)
				CreateTeamSubscription(t, testApi.App, owner)
				member := tt.member(t, testApi.App, owner)

				resp := testApi.TestApi.Get(
					fmt.Sprintf("/teams/%s/subscriptions/active", owner.Team.ID),
					core.CreateTokenHeader(t, testApi.App, member.User.Email),
				)

				assert.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
				assert.Contains(t, resp.Body.String(), "sub_1")
			})
		})
	}
}

func TestApi_Payments_ExpectedFailures(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	tests := []struct {
		name    string
		send    func(t *testing.T, testApi *apis.TestApi, client *services.MockPaymentClient, owner *models.TeamInfoModel) *httptest.ResponseRecorder
		status  int
		message string
	}{
		{
			name: "checkout with an unknown price",
			send: func(t *testing.T, testApi *apis.TestApi, client *services.MockPaymentClient, owner *models.TeamInfoModel) *httptest.ResponseRecorder {
				return testApi.TestApi.Post(
					fmt.Sprintf("/teams/%s/subscriptions/checkout-session", owner.Team.ID),
					core.CreateTokenHeader(t, testApi.App, owner.User.Email),
					apis.StripePaymentPayload{PriceID: "price_unknown"},
				)
			},
			status:  http.StatusBadRequest,
			message: "price not found or inactive",
		},
		{
			name: "billing portal without a subscription",
			send: func(t *testing.T, testApi *apis.TestApi, client *services.MockPaymentClient, owner *models.TeamInfoModel) *httptest.ResponseRecorder {
				client.ConfigFunc = func() *conf.StripeConfig {
					return &conf.StripeConfig{StripeAppUrl: "http://localhost"}
				}
				return testApi.TestApi.Post(
					fmt.Sprintf("/teams/%s/subscriptions/billing-portals", owner.Team.ID),
					core.CreateTokenHeader(t, testApi.App, owner.User.Email),
				)
			},
			status:  http.StatusBadRequest,
			message: "subscribe to a plan first",
		},
		{
			name: "checkout session without a subscription",
			send: func(t *testing.T, testApi *apis.TestApi, client *services.MockPaymentClient, owner *models.TeamInfoModel) *httptest.ResponseRecorder {
				client.FindCheckoutSessionByStripeIdFunc = func(string) (*stripe.CheckoutSession, error) {
					return &stripe.CheckoutSession{ID: "cs_points"}, nil
				}
				return testApi.TestApi.Get("/subscriptions/checkout-session/cs_points", core.CreateTokenHeader(t, testApi.App, owner.User.Email))
			},
			status:  http.StatusNotFound,
			message: "subscription not found",
		},
		{
			name: "checkout session whose subscription is not stored yet",
			send: func(t *testing.T, testApi *apis.TestApi, client *services.MockPaymentClient, owner *models.TeamInfoModel) *httptest.ResponseRecorder {
				client.FindCheckoutSessionByStripeIdFunc = func(string) (*stripe.CheckoutSession, error) {
					return &stripe.CheckoutSession{ID: "cs_new", Subscription: &stripe.Subscription{ID: "sub_unsynced"}}, nil
				}
				return testApi.TestApi.Get("/subscriptions/checkout-session/cs_new", core.CreateTokenHeader(t, testApi.App, owner.User.Email))
			},
			status:  http.StatusNotFound,
			message: "checkout session not found",
		},
		{
			// The payment page tells people to switch accounts only for this status.
			name: "checkout session of another person's team",
			send: func(t *testing.T, testApi *apis.TestApi, client *services.MockPaymentClient, owner *models.TeamInfoModel) *httptest.ResponseRecorder {
				sub := CreateTeamSubscription(t, testApi.App, owner)
				client.FindCheckoutSessionByStripeIdFunc = func(string) (*stripe.CheckoutSession, error) {
					return &stripe.CheckoutSession{ID: "cs_team", Subscription: &stripe.Subscription{ID: sub.ID}}, nil
				}
				other := CreateTeamAndOwner(t, testApi.App)
				return testApi.TestApi.Get("/subscriptions/checkout-session/cs_team", core.CreateTokenHeader(t, testApi.App, other.User.Email))
			},
			status:  http.StatusForbidden,
			message: "you are not a member of the team",
		},
		{
			name: "delete a team that has a plan",
			send: func(t *testing.T, testApi *apis.TestApi, client *services.MockPaymentClient, owner *models.TeamInfoModel) *httptest.ResponseRecorder {
				CreateTeamSubscription(t, testApi.App, owner)
				return testApi.TestApi.Delete(fmt.Sprintf("/teams/%s", owner.Team.ID), core.CreateTokenHeader(t, testApi.App, owner.User.Email))
			},
			status:  http.StatusConflict,
			message: "The plan hasn't ended yet",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				testApi := apis.SetupApi(t, ctx, db)
				core.CreateProductsAndPrices(t, testApi.App)
				client := core.ExtractTestPaymentClient(t, testApi.App)
				owner := CreateTeamAndOwner(t, testApi.App)

				resp := tt.send(t, testApi, client, owner)

				assert.Equal(t, tt.status, resp.Code, resp.Body.String())
				assert.Contains(t, resp.Body.String(), tt.message)
			})
		})
	}
}
