package services_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	stripe "github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/apierrors"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/types"
)

func upsertSubscription(t *testing.T, adapter stores.StorageAdapterInterface, customerID, id string, status models.StripeSubscriptionStatus, created, trialEnd time.Time) {
	t.Helper()
	require.NoError(t, adapter.Subscription().UpsertSubscription(t.Context(), &models.StripeSubscription{
		ID: id, StripeCustomerID: customerID, Status: status, Metadata: map[string]string{},
		ItemID: "item_" + id, PriceID: services.ProMonthlyPrice.ID, Quantity: 1,
		Created: created, TrialEnd: types.Pointer(trialEnd),
	}))
}

func TestSubscriptionStatusRules(t *testing.T) {
	t.Parallel()
	const proLimit = int64(77_000)
	past, future := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	tests := []struct {
		name     string
		status   models.StripeSubscriptionStatus
		trialEnd time.Time
		access   bool // keeps the plan and its AI limit
		unended  bool // blocks a second checkout, allows the portal
		keeps    bool // blocks deleting the user
	}{
		{"active", models.StripeSubscriptionStatusActive, past, true, true, true},
		{"trialing", models.StripeSubscriptionStatusTrialing, future, true, true, true},
		{"trialing past its end", models.StripeSubscriptionStatusTrialing, past, false, true, true},
		{"past_due", models.StripeSubscriptionStatusPastDue, past, true, true, true},
		{"unpaid", models.StripeSubscriptionStatusUnpaid, past, false, true, true},
		{"paused", models.StripeSubscriptionStatusPaused, past, false, true, true},
		{"canceled", models.StripeSubscriptionStatusCanceled, past, false, false, false},
		{"incomplete", models.StripeSubscriptionStatusIncomplete, past, false, false, true},
		{"incomplete_expired", models.StripeSubscriptionStatusIncompleteExpired, past, false, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				adapter := stores.NewDbAdapterDecorators(db)
				client := services.NewMockPaymentClient()
				payment := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
				require.NoError(t, payment.UpsertPriceProductFromStripe(ctx))
				require.NoError(t, adapter.PlanFeatures().InsertIfMissing(ctx, &models.PlanFeatures{
					StripeProductID: services.ProProduct.ID, DailyAiTokens: proLimit,
				}))
				checkouts := 0
				client.CreateCheckoutSessionFunc = func(context.Context, string, *models.Team, string, int64, *int64) (*stripe.CheckoutSession, error) {
					checkouts++
					return &stripe.CheckoutSession{URL: "https://checkout.example"}, nil
				}
				client.ConfigFunc = func() *conf.StripeConfig { return &conf.StripeConfig{} }
				client.CreatePortalConfigurationFunc = func(...*stripe.BillingPortalConfigurationCreateFeaturesSubscriptionUpdateProductParams) (string, error) {
					return "bpc_1", nil
				}
				client.CreateBillingPortalSessionFunc = func(string, string, string) (*stripe.BillingPortalSession, error) {
					return &stripe.BillingPortalSession{URL: "https://portal.example"}, nil
				}
				user := stores.CreateUserWithOptions(t, adapter).User
				team := stores.CreateTeamAndMemberWithOptions(t, adapter, &user).Team
				teamCustomer := services.TestHelperCreateTeamCustomer(t, payment, &team, &user)
				userCustomer, err := adapter.Customer().CreateCustomer(ctx, &models.StripeCustomer{
					ID: "cus_personal", Email: user.Email, UserID: &user.ID, CustomerType: models.StripeCustomerTypeUser,
				})
				require.NoError(t, err)
				upsertSubscription(t, adapter, teamCustomer.ID, "sub_team", tt.status, past, tt.trialEnd)
				upsertSubscription(t, adapter, userCustomer.ID, "sub_user", tt.status, past, tt.trialEnd)

				limit, err := services.NewAiUsageService(adapter).GetDailyLimit(ctx, team.ID)
				require.NoError(t, err)
				assert.Equal(t, tt.access, limit == proLimit, "AI limit is %d", limit)

				userSub, err := adapter.Subscription().FindActiveSubscriptionByCustomerId(ctx, userCustomer.ID)
				require.NoError(t, err)
				assert.Equal(t, tt.access, userSub != nil, "personal plan")

				client.ListSubscriptionsFunc = func(context.Context, string) ([]*stripe.Subscription, error) {
					return []*stripe.Subscription{{ID: "sub_team", Status: stripe.SubscriptionStatus(tt.status)}}, nil
				}
				_, err = payment.CreateCheckoutSession(ctx, teamCustomer.ID, services.ProMonthlyPrice.ID)
				if tt.unended {
					var appErr *apierrors.AppError
					require.ErrorAs(t, err, &appErr)
					assert.Equal(t, http.StatusConflict, appErr.GetStatus())
					assert.Contains(t, appErr.Error(), "billing portal")
					assert.Zero(t, checkouts, "no checkout must be created")
				} else {
					assert.NoError(t, err)
				}

				_, err = payment.CreateBillingPortalSession(ctx, teamCustomer.ID)
				if tt.unended {
					assert.NoError(t, err)
				} else {
					assert.ErrorContains(t, err, "subscribe to a plan first")
				}

				checker := services.NewConstraintCheckerService(adapter)
				_, userErr := checker.CannotHaveValidUserSubscription(ctx, user.ID)
				if tt.keeps {
					assert.ErrorContains(t, userErr, "user whose plan hasn't ended yet")
				} else {
					assert.NoError(t, userErr)
				}
			})
		})
	}
}
