package services_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/apierrors"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

// stripePlan is a plan as Stripe returns it.
func stripePlan(id, customerID string, status stripe.SubscriptionStatus) *stripe.Subscription {
	return &stripe.Subscription{
		ID:       id,
		Customer: &stripe.Customer{ID: customerID},
		Status:   status,
		Created:  1_700_000_000,
		Metadata: map[string]string{},
		Items: &stripe.SubscriptionItemList{Data: []*stripe.SubscriptionItem{{
			ID: "item_" + id, Price: services.ProMonthlyPrice, Quantity: 1,
			CurrentPeriodStart: 1_700_000_000, CurrentPeriodEnd: 1_702_592_000,
		}}},
	}
}

// planSetup returns a team's customer, and the products and prices that plans need.
func planSetup(t *testing.T, ctx context.Context, db database.Dbx) (*stores.StorageAdapterDecorator, *services.MockPaymentClient, services.PaymentService, *models.StripeCustomer) {
	t.Helper()
	adapter := stores.NewDbAdapterDecorators(db)
	client := services.NewMockPaymentClient()
	payment := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
	require.NoError(t, payment.UpsertPriceProductFromStripe(ctx))
	return adapter, client, payment, newTeamCustomer(t, adapter, payment)
}

func newTeamCustomer(t *testing.T, adapter stores.StorageAdapterInterface, payment services.PaymentService) *models.StripeCustomer {
	t.Helper()
	owner := stores.CreateUser(adapter, t.Context(), uuid.NewString()+"@example.com")
	team := stores.CreateTeamAndMemberWithOptions(t, adapter, owner).Team
	return services.TestHelperCreateTeamCustomer(t, payment, &team, owner)
}

// savedStatus returns the status we saved for a plan, or "" if we don't have it.
func savedStatus(t *testing.T, ctx context.Context, adapter stores.StorageAdapterInterface, id string) models.StripeSubscriptionStatus {
	t.Helper()
	saved, err := adapter.Subscription().FindSubscriptionsWithPriceProductByIds(ctx, id)
	require.NoError(t, err)
	if len(saved) == 0 || saved[0] == nil {
		return ""
	}
	return saved[0].Status
}

// Two events about one plan can arrive at the same moment. The one that asked Stripe first must
// not save its older answer over the newer one.
func TestStripeService_UpsertSubscriptionByIds_OverlappingEvents(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		adapter, client, payment, customer := planSetup(t, ctx, db)

		// The first event gets the running plan from Stripe. Before it can save it, the plan is
		// cancelled and the second event arrives.
		second := make(chan error, 1)
		calls := 0
		client.FindSubscriptionByStripeIdFunc = func(id string) (*stripe.Subscription, error) {
			calls++
			if calls > 1 {
				return stripePlan(id, customer.ID, stripe.SubscriptionStatusCanceled), nil
			}
			go func() { second <- payment.UpsertSubscriptionByIds(ctx, customer.ID, id) }()
			testdb.WaitUntilBlocked(t, db, 1)
			return stripePlan(id, customer.ID, stripe.SubscriptionStatusActive), nil
		}
		require.NoError(t, payment.UpsertSubscriptionByIds(ctx, customer.ID, "sub_1"))
		require.NoError(t, <-second)

		// The newer state wins.
		assert.Equal(t, models.StripeSubscriptionStatusCanceled, savedStatus(t, ctx, adapter, "sub_1"))
	})
}

// A team must not be able to pay for two plans. Stripe decides what is running, because our
// copy can be late.
func TestStripeService_CreateCheckoutSession_AsksStripe(t *testing.T) {
	t.Parallel()
	const conflict, unavailable = http.StatusConflict, http.StatusServiceUnavailable
	tests := []struct {
		name       string
		saved      models.StripeSubscriptionStatus // our copy, if any
		inStripe   stripe.SubscriptionStatus
		closeErr   error
		listErr    error
		wantStatus int   // 0 means that the checkout starts
		wantTrial  int64 // days
	}{
		{name: "first plan gets a trial", wantTrial: 14},
		{name: "plan we don't know yet", inStripe: stripe.SubscriptionStatusTrialing, wantStatus: conflict},
		{name: "plan that ended, which we don't know yet", saved: models.StripeSubscriptionStatusActive, inStripe: stripe.SubscriptionStatusCanceled},
		{name: "ended plan we never saw gets no second trial", inStripe: stripe.SubscriptionStatusCanceled},
		{name: "older checkout was just paid", closeErr: errors.New("not open"), wantStatus: unavailable},
		{name: "Stripe doesn't answer", listErr: errors.New("timeout"), wantStatus: unavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				adapter, client, payment, customer := planSetup(t, ctx, db)
				if tt.saved != "" {
					upsertSubscription(t, adapter, customer.ID, "sub_1", tt.saved, time.Now(), time.Now())
				}

				// Write down the order of the calls to Stripe.
				var calls []string
				var trial *int64
				client.ExpireOpenCheckoutSessionsFunc = func(context.Context, string) error {
					calls = append(calls, "close")
					return tt.closeErr
				}
				client.ListSubscriptionsFunc = func(context.Context, string) ([]*stripe.Subscription, error) {
					calls = append(calls, "list")
					if tt.inStripe == "" {
						return nil, tt.listErr
					}
					return []*stripe.Subscription{stripePlan("sub_1", customer.ID, tt.inStripe)}, tt.listErr
				}
				client.CreateCheckoutSessionFunc = func(_ context.Context, _ string, _ *models.Team, _ string, _ int64, days *int64) (*stripe.CheckoutSession, error) {
					calls = append(calls, "create")
					trial = days
					return &stripe.CheckoutSession{URL: "https://checkout.example"}, nil
				}

				_, err := payment.CreateCheckoutSession(ctx, customer.ID, services.ProMonthlyPrice.ID)

				// Refused, with a reason, and without a new checkout.
				if tt.wantStatus != 0 {
					var appErr *apierrors.AppError
					require.ErrorAs(t, err, &appErr)
					assert.Equal(t, tt.wantStatus, appErr.GetStatus())
					assert.NotContains(t, calls, "create")
					return
				}

				// Started. Older checkouts are closed first: one that was paid just before then
				// shows up in the list.
				require.NoError(t, err)
				assert.Equal(t, []string{"close", "list", "create"}, calls)
				if tt.wantTrial == 0 {
					assert.Nil(t, trial)
				} else if assert.NotNil(t, trial) {
					assert.Equal(t, tt.wantTrial, *trial)
				}
			})
		})
	}
}

// A webhook can get lost, so a job compares our copy with Stripe. Afterwards both must agree.
func TestStripeService_SyncTeamPlans(t *testing.T) {
	t.Parallel()
	const active, canceled = models.StripeSubscriptionStatusActive, models.StripeSubscriptionStatusCanceled
	tests := []struct {
		name     string
		saved    models.StripeSubscriptionStatus // our copy, if any
		inStripe []*stripe.Subscription
		want     models.StripeSubscriptionStatus
	}{
		{"the end of a plan was missed", active, []*stripe.Subscription{stripePlan("sub_1", "", stripe.SubscriptionStatusCanceled)}, canceled},
		{"a new plan was missed", "", []*stripe.Subscription{stripePlan("sub_1", "", stripe.SubscriptionStatusActive)}, active},
		// More likely a wrong API key than a plan that vanished, so it must not take the plan away.
		{"Stripe lists nothing", active, nil, active},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				adapter, client, payment, customer := planSetup(t, ctx, db)
				if tt.saved != "" {
					upsertSubscription(t, adapter, customer.ID, "sub_1", tt.saved, time.Now(), time.Now())
				}
				client.ListSubscriptionsFunc = func(context.Context, string) ([]*stripe.Subscription, error) {
					for _, sub := range tt.inStripe {
						sub.Customer.ID = customer.ID
					}
					return tt.inStripe, nil
				}

				more, err := payment.SyncTeamPlans(ctx, 0)

				require.NoError(t, err)
				assert.False(t, more)
				assert.Equal(t, tt.want, savedStatus(t, ctx, adapter, "sub_1"))
			})
		})
	}
}

// A missed seat change or plan switch leaves the status alone, but the rest must be corrected too.
// A plan that already matches isn't written again.
func TestStripeService_SyncTeamPlans_OnlySavesDifferences(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		// A plan that is the same here and in Stripe.
		adapter, client, payment, customer := planSetup(t, ctx, db)
		plan := stripePlan("sub_1", customer.ID, stripe.SubscriptionStatusActive)
		require.NoError(t, payment.(*services.StripeService).UpsertSubscriptionFromStripe(ctx, plan))
		client.ListSubscriptionsFunc = func(context.Context, string) ([]*stripe.Subscription, error) {
			return []*stripe.Subscription{plan}, nil
		}
		saves := 0
		delegate := adapter.SubscriptionFunc.Delegate
		adapter.SubscriptionFunc.UpsertSubscriptionFunc = func(ctx context.Context, sub *models.StripeSubscription) error {
			saves++
			return delegate.UpsertSubscription(ctx, sub)
		}

		// Nothing to do.
		_, err := payment.SyncTeamPlans(ctx, 0)
		require.NoError(t, err)
		assert.Zero(t, saves)

		// In Stripe, the team switched its plan, added seats and cancelled for later.
		plan.Items.Data[0].Price = services.AdvancedMonthlyPrice
		plan.Items.Data[0].Quantity = 3
		plan.CancelAt = 1_702_592_000
		_, err = payment.SyncTeamPlans(ctx, 0)
		require.NoError(t, err)
		saved, err := adapter.Subscription().FindSubscriptionsWithPriceProductByIds(ctx, "sub_1")
		require.NoError(t, err)
		assert.Equal(t, services.AdvancedMonthlyPrice.ID, saved[0].PriceID)
		assert.Equal(t, int64(3), saved[0].Quantity)
		require.NotNil(t, saved[0].CancelAt)
		assert.Equal(t, int64(1_702_592_000), saved[0].CancelAt.Unix())

		// Now they match again.
		_, err = payment.SyncTeamPlans(ctx, 0)
		require.NoError(t, err)
		assert.Equal(t, 1, saves)
	})
}

// One team that fails must not stop the check of the others, and every team gets its turn.
func TestStripeService_SyncTeamPlans_ChecksEveryTeam(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		// 21 teams are one more than a page.
		adapter, client, payment, first := planSetup(t, ctx, db)
		for range 20 {
			newTeamCustomer(t, adapter, payment)
		}
		checked := map[string]int{}
		client.ListSubscriptionsFunc = func(_ context.Context, customerID string) ([]*stripe.Subscription, error) {
			checked[customerID]++
			if customerID == first.ID {
				return nil, errors.New("timeout")
			}
			return nil, nil
		}

		more, firstErr := payment.SyncTeamPlans(ctx, 0)
		assert.True(t, more)
		assert.Len(t, checked, 20)
		more, secondErr := payment.SyncTeamPlans(ctx, 1)
		assert.False(t, more)

		// Each team was checked once, and the failure is reported.
		assert.Len(t, checked, 21)
		assert.Equal(t, 1, checked[first.ID])
		assert.ErrorContains(t, errors.Join(firstErr, secondErr), "sync plans of customer "+first.ID)
	})
}
