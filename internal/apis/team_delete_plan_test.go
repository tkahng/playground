package apis_test

import (
	"context"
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
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
)

// findSubscription reads a subscription without its customer, which may be deleted.
func findSubscription(t testing.TB, app *core.BaseApp, id string) *models.StripeSubscription {
	t.Helper()
	subs, err := app.Adapter().Subscription().ListSubscriptions(t.Context(), &stores.StripeSubscriptionListFilter{Ids: []string{id}})
	require.NoError(t, err)
	require.Len(t, subs, 1)
	return subs[0]
}

// An owner can delete a team whose plan has ended or whose first payment never came. The subscription
// stays as billing history, and everything that reads it still works.
func TestApi_DeleteTeam_KeepsEndedSubscription(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	for _, status := range []models.StripeSubscriptionStatus{
		models.StripeSubscriptionStatusCanceled,
		models.StripeSubscriptionStatusIncompleteExpired,
	} {
		t.Run(string(status), func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				// A team with a subscription that no longer gives access.
				testApi := setupWebhookTestApi(t, ctx, db)
				app := testApi.App
				core.CreateProductsAndPrices(t, app)
				owner := CreateTeamAndOwner(t, app)
				sub := CreateTeamSubscription(t, app, owner, core.SubscriptionWithStatus(status))

				// The owner deletes the team.
				resp := testApi.TestApi.Delete("/teams/"+owner.Team.ID.String(), core.CreateTokenHeader(t, app, owner.User.Email))
				require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
				team, err := app.Adapter().TeamGroup().FindTeamByID(ctx, owner.Team.ID)
				require.NoError(t, err)
				assert.Nil(t, team)

				// The customer went with the team, but the subscription still names it.
				customer, err := app.Payment().FindCustomerByTeamId(ctx, owner.Team.ID)
				require.NoError(t, err)
				assert.Nil(t, customer)
				kept := findSubscription(t, app, sub.ID)
				assert.Equal(t, status, kept.Status)
				assert.Equal(t, sub.StripeCustomerID, kept.StripeCustomerID)

				// Admins still see it in the list and on its own page.
				admin := core.CreateUserWithOptions(t, app, core.UserWithEmail("admin@example.com"), core.UserWithPermission(shared.PermissionNameAdmin))
				adminAuth := core.CreateTokenHeader(t, app, admin.User.Email)
				for _, path := range []string{"/admin/subscriptions", "/admin/subscriptions/" + sub.ID} {
					resp = testApi.TestApi.Get(path, adminAuth)
					assert.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
					assert.Contains(t, resp.Body.String(), sub.ID)
				}

				// A return to the old checkout page finds no team to show.
				core.ExtractTestPaymentClient(t, app).FindCheckoutSessionByStripeIdFunc = func(string) (*stripe.CheckoutSession, error) {
					return &stripe.CheckoutSession{Subscription: &stripe.Subscription{ID: sub.ID}}, nil
				}
				resp = testApi.TestApi.Get("/subscriptions/checkout-session/cs_1", core.CreateTokenHeader(t, app, owner.User.Email))
				assert.Equal(t, http.StatusNotFound, resp.Code, resp.Body.String())

				// A seat update that was still queued has nothing to do.
				assert.NoError(t, app.Payment().VerifyAndUpdateTeamSubscriptionQuantity(ctx, owner.Team.ID))
				assert.Empty(t, core.ExtractTestPaymentClient(t, app).SubscriptionItems)
			})
		})
	}
}

// Stripe can send an event about a subscription after its team was deleted. It updates the
// kept row. An event for a customer we never knew still fails, so that Stripe sends it again.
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

		// A late event about the canceled plan brings new details.
		update := stubSubscription(t, testApi, saved.StripeCustomerID, saved.PriceID, "prod_pro")
		update.Status = stripe.SubscriptionStatusCanceled
		update.Metadata = map[string]string{"note": "late"}
		code := deliverWebhook(t, testApi, stripeEvent(t, stripe.EventTypeCustomerSubscriptionDeleted, update))
		assert.Equal(t, http.StatusNoContent, code)
		assert.Equal(t, "late", findSubscription(t, app, saved.ID).Metadata["note"])

		// Neither the customer nor the subscription is known.
		update.ID = "sub_unknown"
		update.Customer = &stripe.Customer{ID: "cus_unknown"}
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
				CreateTeamSubscription(t, app, owner, core.SubscriptionWithStatus(tt.status), core.SubscriptionWithCancelAtPeriodEnd(tt.canceled))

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
func TestApi_DeleteAccount_KeepsEndedPersonalSubscription(t *testing.T) {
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

		// Stripe gives up on the payment. Now they can, and the subscription is kept.
		sub.Status = models.StripeSubscriptionStatusIncompleteExpired
		require.NoError(t, app.Adapter().Subscription().UpsertSubscription(ctx, sub))
		resp = testApi.TestApi.Delete("/auth/me", core.CreateTokenHeader(t, app, user.Email))
		require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
		assert.Equal(t, customer.ID, findSubscription(t, app, "sub_personal").StripeCustomerID)
	})
}
