package apis_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
)

// countRows counts the saved subscriptions and customers, and the jobs that mark a customer as
// deleted in Stripe.
func countRows(t testing.TB, ctx context.Context, db database.Dbx) (subscriptions, customers, deletedJobs int) {
	t.Helper()
	require.NoError(t, db.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM billing.stripe_subscriptions),
		(SELECT count(*) FROM billing.stripe_customers WHERE team_id IS NOT NULL),
		(SELECT count(*) FROM app.jobs WHERE kind = 'customer_deleted_job')`).Scan(&subscriptions, &customers, &deletedJobs))
	return subscriptions, customers, deletedJobs
}

// An owner can delete a team whose plan has ended or whose first payment never came. Its
// billing data goes with it, because Stripe keeps the history.
func TestApi_DeleteTeam_DeletesEndedPlan(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	for _, status := range []models.StripeSubscriptionStatus{
		models.StripeSubscriptionStatusCanceled,
		models.StripeSubscriptionStatusIncompleteExpired,
	} {
		t.Run(string(status), func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				// A team with an ended plan, here and in Stripe.
				testApi := apis.SetupApi(t, ctx, db)
				app := testApi.App
				core.CreateProductsAndPrices(t, app)
				owner := CreateTeamAndOwner(t, app)
				sub := CreateTeamSubscription(t, app, owner, core.SubscriptionWithStatus(status))
				client := core.ExtractTestPaymentClient(t, app)
				client.ListSubscriptionsFunc = func(context.Context, string) ([]*stripe.Subscription, error) {
					return []*stripe.Subscription{{ID: sub.ID, Status: stripe.SubscriptionStatus(status)}}, nil
				}
				var closedFor string
				client.ExpireOpenCheckoutSessionsFunc = func(_ context.Context, customerID string) error {
					closedFor = customerID
					return nil
				}

				// The owner deletes the team.
				resp := testApi.TestApi.Delete("/teams/"+owner.Team.ID.String(), core.CreateTokenHeader(t, app, owner.User.Email))
				require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())

				// The team and its billing data are gone, and its checkouts are closed.
				team, err := app.Adapter().TeamGroup().FindTeamByID(ctx, owner.Team.ID)
				require.NoError(t, err)
				assert.Nil(t, team)
				subscriptions, customers, _ := countRows(t, ctx, db)
				assert.Zero(t, subscriptions)
				assert.Zero(t, customers)
				assert.Equal(t, sub.StripeCustomerID, closedFor)

				// A job will mark that customer in Stripe. It needs the ID, because our row is gone.
				var customerID string
				require.NoError(t, db.QueryRow(ctx, "SELECT payload->>'CustomerID' FROM app.jobs WHERE kind = 'customer_deleted_job'").Scan(&customerID))
				assert.Equal(t, sub.StripeCustomerID, customerID)

				// A seat update that was still queued has nothing to do.
				assert.NoError(t, app.Payment().VerifyAndUpdateTeamSubscriptionQuantity(ctx, owner.Team.ID))
				assert.Empty(t, client.SubscriptionItems)
			})
		})
	}
}

// The event that a plan has ended can arrive late or never. Stripe knows that it has ended, so the
// owner can delete the team.
func TestApi_DeleteTeam_PlanEndedOnlyInStripe(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		// Our copy still says that the plan is active.
		testApi := apis.SetupApi(t, ctx, db)
		app := testApi.App
		core.CreateProductsAndPrices(t, app)
		owner := CreateTeamAndOwner(t, app)
		sub := CreateTeamSubscription(t, app, owner, core.SubscriptionWithStatus(models.StripeSubscriptionStatusActive))
		core.ExtractTestPaymentClient(t, app).ListSubscriptionsFunc = func(context.Context, string) ([]*stripe.Subscription, error) {
			return []*stripe.Subscription{{ID: sub.ID, Status: stripe.SubscriptionStatusCanceled}}, nil
		}

		// The owner deletes the team, and its billing data goes with it.
		resp := testApi.TestApi.Delete("/teams/"+owner.Team.ID.String(), core.CreateTokenHeader(t, app, owner.User.Email))
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		subscriptions, customers, _ := countRows(t, ctx, db)
		assert.Zero(t, subscriptions)
		assert.Zero(t, customers)
	})
}

// Stripe has the last word on what it could still bill. Nothing may be deleted while a plan
// runs there that we don't know yet, or while Stripe doesn't answer.
func TestApi_DeleteTeam_RefusedByStripe(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	running := func(context.Context, string) ([]*stripe.Subscription, error) {
		return []*stripe.Subscription{
			{ID: "sub_old", Status: stripe.SubscriptionStatusCanceled},
			{ID: "sub_new", Status: stripe.SubscriptionStatusTrialing},
		}, nil
	}
	tests := []struct {
		name    string
		close   func(context.Context, string) error
		list    func(context.Context, string) ([]*stripe.Subscription, error)
		status  int
		message string
	}{
		{"a plan was just paid", nil, running, http.StatusConflict, "The plan hasn't ended yet"},
		{"a checkout can't be closed", func(context.Context, string) error { return errors.New("not open") }, nil, http.StatusServiceUnavailable, "nothing was deleted"},
		{"plans can't be listed", nil, func(context.Context, string) ([]*stripe.Subscription, error) { return nil, errors.New("timeout") }, http.StatusServiceUnavailable, "nothing was deleted"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				// Our own data says that the plan has ended.
				testApi := apis.SetupApi(t, ctx, db)
				app := testApi.App
				core.CreateProductsAndPrices(t, app)
				owner := CreateTeamAndOwner(t, app)
				CreateTeamSubscription(t, app, owner, core.SubscriptionWithStatus(models.StripeSubscriptionStatusCanceled))
				client := core.ExtractTestPaymentClient(t, app)
				client.ExpireOpenCheckoutSessionsFunc = tt.close
				client.ListSubscriptionsFunc = tt.list

				// The owner is refused with a reason.
				resp := testApi.TestApi.Delete("/teams/"+owner.Team.ID.String(), core.CreateTokenHeader(t, app, owner.User.Email))
				assert.Equal(t, tt.status, resp.Code, resp.Body.String())
				assert.Contains(t, resp.Body.String(), tt.message)

				// Everything is still there, and nothing gets marked in Stripe.
				team, err := app.Adapter().TeamGroup().FindTeamByID(ctx, owner.Team.ID)
				require.NoError(t, err)
				assert.NotNil(t, team)
				subscriptions, customers, deletedJobs := countRows(t, ctx, db)
				assert.Equal(t, []int{1, 1, 0}, []int{subscriptions, customers, deletedJobs})
			})
		})
	}
}

// Stripe can send an event about an ended plan after its team was deleted. It must be accepted,
// or Stripe keeps sending it. A running plan without a customer is a fault and still fails.
func TestStripeWebhook_SubscriptionOfDeletedTeam(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		// The owner deletes the team after its plan was canceled.
		testApi := setupWebhookTestApi(t, ctx, db)
		app := testApi.App
		core.CreateProductsAndPrices(t, app)
		owner := CreateTeamAndOwner(t, app)
		saved := CreateTeamSubscription(t, app, owner, core.SubscriptionWithStatus(models.StripeSubscriptionStatusCanceled))
		resp := testApi.TestApi.Delete("/teams/"+owner.Team.ID.String(), core.CreateTokenHeader(t, app, owner.User.Email))
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())

		// A late event about the ended plan is accepted, and doesn't bring the plan back.
		update := stubSubscription(t, testApi, saved.StripeCustomerID, saved.PriceID, "prod_pro")
		update.Status = stripe.SubscriptionStatusCanceled
		code := deliverWebhook(t, testApi, stripeEvent(t, stripe.EventTypeCustomerSubscriptionDeleted, update))
		assert.Equal(t, http.StatusNoContent, code)
		subscriptions, _, _ := countRows(t, ctx, db)
		assert.Zero(t, subscriptions)

		// The same event about a running plan fails.
		update.Status = stripe.SubscriptionStatusActive
		code = deliverWebhook(t, testApi, stripeEvent(t, stripe.EventTypeCustomerSubscriptionUpdated, update))
		assert.Equal(t, http.StatusNotFound, code)
	})
}

// A team can't be deleted while Stripe could still bill its plan, and the answer says why.
func TestApi_DeleteTeam_RefusedUntilPlanEnds(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	tests := []struct {
		name     string
		status   models.StripeSubscriptionStatus
		canceled bool // ends with the paid period
	}{
		{"active", models.StripeSubscriptionStatusActive, false},
		{"active, canceled at period end", models.StripeSubscriptionStatusActive, true},
		{"trialing", models.StripeSubscriptionStatusTrialing, false},
		{"past_due", models.StripeSubscriptionStatusPastDue, false},
		{"unpaid", models.StripeSubscriptionStatusUnpaid, false},
		{"paused", models.StripeSubscriptionStatusPaused, false},
		{"incomplete, first payment still open", models.StripeSubscriptionStatusIncomplete, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				testApi := apis.SetupApi(t, ctx, db)
				app := testApi.App
				core.CreateProductsAndPrices(t, app)
				owner := CreateTeamAndOwner(t, app)
				sub := CreateTeamSubscription(t, app, owner, core.SubscriptionWithStatus(tt.status), core.SubscriptionWithCancelAtPeriodEnd(tt.canceled))
				core.ExtractTestPaymentClient(t, app).ListSubscriptionsFunc = func(context.Context, string) ([]*stripe.Subscription, error) {
					return []*stripe.Subscription{{ID: sub.ID, Status: stripe.SubscriptionStatus(tt.status)}}, nil
				}

				// The owner is refused with a reason.
				resp := testApi.TestApi.Delete("/teams/"+owner.Team.ID.String(), core.CreateTokenHeader(t, app, owner.User.Email))
				assert.Equal(t, http.StatusConflict, resp.Code, resp.Body.String())
				assert.Contains(t, resp.Body.String(), "The plan hasn't ended yet")

				// The team is still there.
				team, err := app.Adapter().TeamGroup().FindTeamByID(ctx, owner.Team.ID)
				require.NoError(t, err)
				assert.NotNil(t, team)
			})
		})
	}
}

// Personal plans are no longer sold, but an ended one from before must not stop someone
// from deleting their account. One whose first payment is still open does.
func TestApi_DeleteAccount_WithEndedPersonalSubscription(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		// A user with a personal subscription that waits for its first payment.
		testApi := apis.SetupApi(t, ctx, db)
		app := testApi.App
		core.CreateProductsAndPrices(t, app)
		user := core.CreateUserWithOptions(t, app, core.UserWithVerifiedNow()).User
		customer, err := app.Adapter().Customer().FindCustomer(ctx, &stores.StripeCustomerFilter{UserIds: []uuid.UUID{user.ID}})
		require.NoError(t, err)
		require.NotNil(t, customer)
		sub := core.CreateStripeSubscriptionWithOptions(t, app, customer.ID,
			core.SubscriptionWithID("sub_personal"), core.SubscriptionWithItemID("item_1"),
			core.SubscriptionWithPriceID("price_pro_month_usd_5000"),
			core.SubscriptionWithStatus(models.StripeSubscriptionStatusIncomplete))

		// Stripe could still bill it, so they can't delete their account yet.
		resp := testApi.TestApi.Delete("/auth/me", core.CreateTokenHeader(t, app, user.Email))
		require.Equal(t, http.StatusBadRequest, resp.Code, resp.Body.String())
		assert.Contains(t, resp.Body.String(), "whose plan hasn't ended yet")

		// Stripe gives up on the payment. Now they can, and the subscription goes with them.
		sub.Status = models.StripeSubscriptionStatusIncompleteExpired
		require.NoError(t, app.Adapter().Subscription().UpsertSubscription(ctx, sub))
		resp = testApi.TestApi.Delete("/auth/me", core.CreateTokenHeader(t, app, user.Email))
		require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
		subscriptions, _, deletedJobs := countRows(t, ctx, db)
		assert.Zero(t, subscriptions)
		assert.Equal(t, 1, deletedJobs)
	})
}
