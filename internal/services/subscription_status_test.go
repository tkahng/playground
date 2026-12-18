package services_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	stripe "github.com/stripe/stripe-go/v82"
	"github.com/tkahng/playground/internal/apierrors"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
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
	const proLimit = int64(77_000)
	past, future := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	tests := []struct {
		name     string
		status   models.StripeSubscriptionStatus
		trialEnd time.Time
		access   bool // keeps the plan and its AI limit
		unended  bool // blocks checkout and deletion, allows the portal
	}{
		{"active", models.StripeSubscriptionStatusActive, past, true, true},
		{"trialing", models.StripeSubscriptionStatusTrialing, future, true, true},
		{"trialing past its end", models.StripeSubscriptionStatusTrialing, past, false, true},
		{"past_due", models.StripeSubscriptionStatusPastDue, past, true, true},
		{"unpaid", models.StripeSubscriptionStatusUnpaid, past, false, true},
		{"paused", models.StripeSubscriptionStatusPaused, past, false, true},
		{"canceled", models.StripeSubscriptionStatusCanceled, past, false, false},
		{"incomplete", models.StripeSubscriptionStatusIncomplete, past, false, false},
		{"incomplete_expired", models.StripeSubscriptionStatusIncompleteExpired, past, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
				adapter := stores.NewDbAdapterDecorators(db)
				client := services.NewMockPaymentClient()
				payment := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
				require.NoError(t, payment.UpsertPriceProductFromStripe(ctx))
				require.NoError(t, adapter.PlanFeatures().InsertIfMissing(ctx, &models.PlanFeatures{
					StripeProductID: services.ProProduct.ID, DailyAiTokens: proLimit,
				}))
				checkouts := 0
				client.CreateCheckoutSessionFunc = func(string, string, int64, *int64) (*stripe.CheckoutSession, error) {
					checkouts++
					return &stripe.CheckoutSession{URL: "https://checkout.example"}, nil
				}
				client.ConfigFunc = func() *conf.StripeConfig { return &conf.StripeConfig{} }
				client.CreatePortalConfigurationFunc = func(...*stripe.BillingPortalConfigurationFeaturesSubscriptionUpdateProductParams) (string, error) {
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

				userSubs, err := adapter.Subscription().FindActiveSubscriptionsByUserIds(ctx, user.ID)
				require.NoError(t, err)
				assert.Equal(t, tt.access, userSubs[0] != nil, "personal plan")

				_, err = payment.CreateCheckoutSession(ctx, teamCustomer.ID, services.ProMonthlyPrice.ID)
				if tt.unended {
					var appErr *apierrors.AppError
					require.ErrorAs(t, err, &appErr)
					assert.Equal(t, http.StatusConflict, appErr.GetStatus())
					assert.Contains(t, appErr.Error(), "billing portal")
					assert.Zero(t, checkouts, "Stripe must not be called")
				} else {
					assert.NoError(t, err)
				}

				_, err = payment.CreateBillingPortalSession(ctx, teamCustomer.ID)
				assert.Equal(t, tt.unended, err == nil, "portal error: %v", err)

				checker := services.NewConstraintCheckerService(adapter)
				_, err = checker.TeamCannotHaveValidSubscription(ctx, team.ID)
				assert.Equal(t, tt.unended, err != nil, "delete team error: %v", err)
				_, err = checker.CannotHaveValidUserSubscription(ctx, user.ID)
				assert.Equal(t, tt.unended, err != nil, "delete user error: %v", err)
			})
		})
	}
}

func TestSubscriptionWithAccessWins(t *testing.T) {
	older, newer := time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour)
	for _, accessIsNewer := range []bool{true, false} {
		database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
			adapter := stores.NewDbAdapterDecorators(db)
			payment := services.NewPaymentService(services.NewMockPaymentClient(), adapter, services.NewDbLedgerService(adapter))
			require.NoError(t, payment.UpsertPriceProductFromStripe(ctx))
			user := stores.CreateUserWithOptions(t, adapter).User
			team := stores.CreateTeamAndMemberWithOptions(t, adapter, &user).Team
			customer := services.TestHelperCreateTeamCustomer(t, payment, &team, &user)
			access, unpaid := older, newer
			if accessIsNewer {
				access, unpaid = newer, older
			}
			upsertSubscription(t, adapter, customer.ID, "sub_access", models.StripeSubscriptionStatusPastDue, access, older)
			upsertSubscription(t, adapter, customer.ID, "sub_unpaid", models.StripeSubscriptionStatusUnpaid, unpaid, older)

			got, err := adapter.Subscription().FindUnendedSubscriptionByCustomerId(ctx, customer.ID)
			require.NoError(t, err)
			require.NotNil(t, got)
			assert.Equal(t, "sub_access", got.ID)
		})
	}
}

func TestNewestSubscriptionWithAccessWins(t *testing.T) {
	older, newer := time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour)
	database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		payment := services.NewPaymentService(services.NewMockPaymentClient(), adapter, services.NewDbLedgerService(adapter))
		require.NoError(t, payment.UpsertPriceProductFromStripe(ctx))
		user := stores.CreateUserWithOptions(t, adapter).User
		team := stores.CreateTeamAndMemberWithOptions(t, adapter, &user).Team
		customer := services.TestHelperCreateTeamCustomer(t, payment, &team, &user)
		upsertSubscription(t, adapter, customer.ID, "sub_newer", models.StripeSubscriptionStatusActive, newer, older)
		upsertSubscription(t, adapter, customer.ID, "sub_older", models.StripeSubscriptionStatusPastDue, older, older)

		byCustomer, err := adapter.Subscription().FindActiveSubscriptionByCustomerId(ctx, customer.ID)
		require.NoError(t, err)
		require.NotNil(t, byCustomer)
		assert.Equal(t, "sub_newer", byCustomer.ID)
		byTeam, err := adapter.Subscription().FindActiveSubscriptionsByTeamIds(ctx, team.ID)
		require.NoError(t, err)
		require.NotNil(t, byTeam[0])
		assert.Equal(t, "sub_newer", byTeam[0].ID)
	})
}
