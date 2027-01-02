package services_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

// trialStripe is a small Stripe that remembers each customer's plans and open checkout.
type trialStripe struct {
	plans map[string][]*stripe.Subscription
	open  map[string]bool
	trial bool // whether the last checkout had a free trial
}

func newTrialStripe(client *services.MockPaymentClient) *trialStripe {
	s := &trialStripe{plans: map[string][]*stripe.Subscription{}, open: map[string]bool{}}
	client.ExpireOpenCheckoutSessionsFunc = func(_ context.Context, customerID string) error {
		delete(s.open, customerID)
		return nil
	}
	client.ListSubscriptionsFunc = func(_ context.Context, customerID string) ([]*stripe.Subscription, error) {
		return s.plans[customerID], nil
	}
	client.CreateCheckoutSessionFunc = func(_ context.Context, customerID string, _ *models.Team, _ string, _ int64, days *int64) (*stripe.CheckoutSession, error) {
		s.open[customerID] = true
		s.trial = days != nil
		return &stripe.CheckoutSession{URL: "https://checkout.example"}, nil
	}
	return s
}

// Everyone gets one free trial, however many teams they create.
func TestStripeService_CreateCheckoutSession_OneTrialPerCreator(t *testing.T) {
	t.Parallel()
	// run gives each case one person with two teams. checkout starts one and reports whether it
	// has a trial.
	run := func(name string, test func(t *testing.T, ctx context.Context, adapter *stores.StorageAdapterDecorator, s *trialStripe, creator *models.User, first, second *models.StripeCustomer, checkout func(*models.StripeCustomer) bool)) {
		t.Run(name, func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				adapter := stores.NewDbAdapterDecorators(db)
				client := services.NewMockPaymentClient()
				payment := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
				require.NoError(t, payment.UpsertPriceProductFromStripe(ctx))
				creator := stores.CreateUser(adapter, ctx, uuid.NewString()+"@example.com")
				customers := make([]*models.StripeCustomer, 0, 2)
				for _, slug := range []string{"first", "second"} {
					team := stores.CreateTeam(adapter, ctx, slug)
					stores.CreateTeamMember(adapter, ctx, team, creator, models.TeamMemberRoleOwner, true)
					customer, err := adapter.Customer().CreateCustomer(ctx, &models.StripeCustomer{
						ID: "cus_" + slug, Email: creator.Email, TeamID: &team.ID, CustomerType: models.StripeCustomerTypeTeam,
					})
					require.NoError(t, err)
					customers = append(customers, customer)
				}
				s := newTrialStripe(client)
				test(t, ctx, adapter, s, creator, customers[0], customers[1], func(customer *models.StripeCustomer) bool {
					_, err := payment.CreateCheckoutSession(ctx, customer.ID, services.ProMonthlyPrice.ID)
					require.NoError(t, err)
					return s.trial
				})
			})
		})
	}

	run("the second team pays from the start", func(t *testing.T, _ context.Context, _ *stores.StorageAdapterDecorator, s *trialStripe, _ *models.User, first, second *models.StripeCustomer, checkout func(*models.StripeCustomer) bool) {
		assert.True(t, checkout(first))
		s.plans[first.ID] = []*stripe.Subscription{{ID: "sub_1", Status: stripe.SubscriptionStatusTrialing}}
		assert.False(t, checkout(second))
	})

	// Otherwise a new trial would only need a deleted team. Stripe still knows its customer.
	run("deleting the first team doesn't bring the trial back", func(t *testing.T, ctx context.Context, adapter *stores.StorageAdapterDecorator, s *trialStripe, _ *models.User, first, second *models.StripeCustomer, checkout func(*models.StripeCustomer) bool) {
		assert.True(t, checkout(first))
		s.plans[first.ID] = []*stripe.Subscription{{ID: "sub_1", Status: stripe.SubscriptionStatusCanceled}}
		require.NoError(t, adapter.TeamGroup().DeleteTeam(ctx, *first.TeamID))
		assert.False(t, checkout(second))
	})

	// Looking at the payment page doesn't use the trial up. It moves to the other team, and the
	// first page is closed, so that only one of them can be paid with a trial.
	run("an unpaid checkout doesn't use the trial", func(t *testing.T, _ context.Context, _ *stores.StorageAdapterDecorator, s *trialStripe, _ *models.User, first, second *models.StripeCustomer, checkout func(*models.StripeCustomer) bool) {
		assert.True(t, checkout(first))
		assert.True(t, checkout(first), "the same team can start again")
		assert.True(t, checkout(second))
		assert.Equal(t, map[string]bool{second.ID: true}, s.open)
	})

	// A team that someone else runs now still belongs to its creator's trial, and the new owner
	// keeps their own.
	run("the creator counts, not the current owner", func(t *testing.T, ctx context.Context, adapter *stores.StorageAdapterDecorator, s *trialStripe, creator *models.User, first, second *models.StripeCustomer, checkout func(*models.StripeCustomer) bool) {
		assert.True(t, checkout(first))
		s.plans[first.ID] = []*stripe.Subscription{{ID: "sub_1", Status: stripe.SubscriptionStatusActive}}

		// The creator hands the second team over and leaves it.
		owner := stores.CreateUser(adapter, ctx, "new-owner@example.com")
		team, err := adapter.TeamGroup().FindTeamByID(ctx, *second.TeamID)
		require.NoError(t, err)
		stores.CreateTeamMember(adapter, ctx, team, owner, models.TeamMemberRoleOwner, true)
		_, err = adapter.TeamMember().DeactivateTeamMembersByUserID(ctx, creator.ID)
		require.NoError(t, err)
		assert.False(t, checkout(second))

		// The new owner creates a team.
		own := stores.CreateTeam(adapter, ctx, "own")
		stores.CreateTeamMember(adapter, ctx, own, owner, models.TeamMemberRoleOwner, true)
		customer, err := adapter.Customer().CreateCustomer(ctx, &models.StripeCustomer{
			ID: "cus_own", Email: owner.Email, TeamID: &own.ID, CustomerType: models.StripeCustomerTypeTeam,
		})
		require.NoError(t, err)
		assert.True(t, checkout(customer))
	})

	run("no trial when the creator's account is gone", func(t *testing.T, ctx context.Context, adapter *stores.StorageAdapterDecorator, _ *trialStripe, creator *models.User, first, _ *models.StripeCustomer, checkout func(*models.StripeCustomer) bool) {
		require.NoError(t, adapter.User().DeleteUser(ctx, creator.ID))
		assert.False(t, checkout(first))
	})
}
