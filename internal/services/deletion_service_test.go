package services_test

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/jobs"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/types"
	"github.com/tkahng/playground/internal/workers"
)

func TestDeletionService_DeleteUser_DuringTeamChange(t *testing.T) {
	t.Parallel()
	// deleteDuring starts the deletion while change is done but not committed yet.
	deleteDuring := func(t *testing.T, ctx context.Context, db database.Dbx, adapter *stores.StorageAdapterDecorator, service services.DeletionService, userID uuid.UUID, change func(txCtx context.Context) error) error {
		deleted := make(chan error, 1)
		require.NoError(t, adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
			if err := change(txCtx); err != nil {
				return err
			}
			go func() { deleted <- service.DeleteUser(ctx, userID) }()
			testdb.WaitUntilBlocked(t, db, 1)
			return nil
		}))
		return <-deleted
	}

	t.Run("joining a team doesn't leave a paid seat", func(t *testing.T) {
		testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
			adapter := stores.NewDbAdapterDecorators(db)
			client := services.NewMockPaymentClient()
			payment := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
			jobService := services.NewJobService(jobs.NewDbJobManager(db))
			service := services.NewDeletionService(adapter, client, services.NewTeamService(adapter, nil), jobService)
			require.NoError(t, payment.UpsertPriceProductFromStripe(ctx))
			owner := stores.CreateUserWithOptions(t, adapter)
			team := stores.CreateTeamAndMemberWithOptions(t, adapter, &owner.User).Team
			customer := services.TestHelperCreateTeamCustomer(t, payment, &team, &owner.User)
			require.NoError(t, adapter.Subscription().UpsertSubscription(ctx, &models.StripeSubscription{
				ID:               "sub_seats",
				StripeCustomerID: customer.ID,
				Status:           models.StripeSubscriptionStatusActive,
				Metadata:         map[string]string{},
				ItemID:           "si_seats",
				PriceID:          services.Prices[0].ID,
				Quantity:         1,
			}))
			user := stores.CreateUser(adapter, ctx, "joining@example.com")

			err := deleteDuring(t, ctx, db, adapter, service, user.ID, func(txCtx context.Context) error {
				stores.CreateTeamMember(adapter, txCtx, &team, user, models.TeamMemberRoleMember, false)
				return jobService.EnqueueTeamSeatsJob(txCtx, &workers.TeamSeatsJobArgs{TeamID: team.ID})
			})

			require.NoError(t, err)
			active, err := adapter.TeamMember().CountTeamMembers(ctx, &stores.TeamMemberFilter{
				TeamIds: []uuid.UUID{team.ID},
				Active:  types.OptionalParam[bool]{IsSet: true, Value: true},
			})
			require.NoError(t, err)
			assert.Equal(t, int64(1), active)
			var seatJobs int
			require.NoError(t, db.QueryRow(ctx, "SELECT count(*) FROM app.jobs WHERE kind = 'team_seats_job'").Scan(&seatJobs))
			assert.Equal(t, 2, seatJobs, "one for joining and one for the deletion")
			require.NoError(t, payment.VerifyAndUpdateTeamSubscriptionQuantity(ctx, team.ID))
			assert.Equal(t, []int64{1}, sentQuantities(client))
		})
	})

	t.Run("a new billing owner is not deleted", func(t *testing.T) {
		testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
			adapter := stores.NewDbAdapterDecorators(db)
			service := services.NewDeletionService(adapter, services.NewMockPaymentClient(), services.NewTeamService(adapter, nil), services.NewJobService(jobs.NewDbJobManager(db)))
			owner := stores.CreateUserWithOptions(t, adapter)
			team := stores.CreateTeamAndMemberWithOptions(t, adapter, &owner.User).Team
			user := stores.CreateUser(adapter, ctx, "new-owner@example.com")
			member := stores.CreateTeamMember(adapter, ctx, &team, user, models.TeamMemberRoleOwner, false)

			err := deleteDuring(t, ctx, db, adapter, service, user.ID, func(txCtx context.Context) error {
				member.HasBillingAccess = true
				_, err := adapter.TeamMember().UpdateTeamMember(txCtx, member)
				return err
			})

			assert.ErrorContains(t, err, "manages billing")
			found, err := adapter.User().FindUserByID(ctx, user.ID)
			require.NoError(t, err)
			assert.NotNil(t, found)
		})
	})
}

// A deletion and a checkout of the same team take turns. Otherwise the deletion could miss a
// checkout that is just being created, and someone could pay for a team that is gone.
func TestDeletionService_DeleteTeam_DuringCheckout(t *testing.T) {
	t.Parallel()
	// setup returns a team that can start a checkout.
	setup := func(t *testing.T, ctx context.Context, db database.Dbx) (*services.MockPaymentClient, services.PaymentService, services.DeletionService, *models.StripeCustomer) {
		adapter := stores.NewDbAdapterDecorators(db)
		client := services.NewMockPaymentClient()
		payment := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		deletion := services.NewDeletionService(adapter, client, services.NewTeamService(adapter, nil), services.NewJobService(jobs.NewDbJobManager(db)))
		require.NoError(t, payment.UpsertPriceProductFromStripe(ctx))
		owner := stores.CreateUserWithOptions(t, adapter)
		team := stores.CreateTeamAndMemberWithOptions(t, adapter, &owner.User).Team
		return client, payment, deletion, services.TestHelperCreateTeamCustomer(t, payment, &team, &owner.User)
	}

	t.Run("a deletion waits for a checkout and closes it", func(t *testing.T) {
		testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
			client, payment, deletion, customer := setup(t, ctx, db)
			var created atomic.Bool
			closed := false
			client.ExpireOpenCheckoutSessionsFunc = func(context.Context, string) error {
				closed = created.Load()
				return nil
			}

			// The deletion starts while Stripe is still creating the checkout.
			deleted := make(chan error, 1)
			client.CreateCheckoutSessionFunc = func(context.Context, string, *models.Team, string, int64, *int64) (*stripe.CheckoutSession, error) {
				go func() { deleted <- deletion.DeleteTeam(ctx, *customer.TeamID) }()
				assert.True(t, testdb.WaitUntilBlocked(t, db, 1))
				created.Store(true)
				return &stripe.CheckoutSession{URL: "https://checkout.example"}, nil
			}
			_, err := payment.CreateCheckoutSession(ctx, customer.ID, services.Prices[0].ID)
			require.NoError(t, err)

			// When the deletion looked for open checkouts, this one existed.
			require.NoError(t, <-deleted)
			assert.True(t, closed)
		})
	})

	t.Run("a checkout waits for a deletion and fails", func(t *testing.T) {
		testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
			client, payment, deletion, customer := setup(t, ctx, db)

			// The checkout starts while the deletion asks Stripe about plans, which is after it
			// closed the open checkouts.
			checkout := make(chan error, 1)
			client.ListSubscriptionsFunc = func(context.Context, string) ([]*stripe.Subscription, error) {
				go func() {
					_, err := payment.CreateCheckoutSession(ctx, customer.ID, services.Prices[0].ID)
					checkout <- err
				}()
				assert.True(t, testdb.WaitUntilBlocked(t, db, 1))
				return nil, nil
			}
			require.NoError(t, deletion.DeleteTeam(ctx, *customer.TeamID))

			// Creating a checkout in Stripe would fail with the test client's own error instead.
			assert.EqualError(t, <-checkout, "customer not found")
		})
	})
}

// Someone who deletes their account can have a points checkout open. It follows the same rule
// as a team's checkout.
func TestDeletionService_DeleteUser_DuringPointsCheckout(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		// A user and a points product.
		adapter := stores.NewDbAdapterDecorators(db)
		client := services.NewMockPaymentClient()
		payment := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		deletion := services.NewDeletionService(adapter, client, services.NewTeamService(adapter, nil), services.NewJobService(jobs.NewDbJobManager(db)))
		require.NoError(t, adapter.Product().UpsertProduct(ctx, catalogProduct(true, "points")))
		price := catalogPrice(true, models.StripePricingTypeOneTime, map[string]string{"points_amount": "100"})
		require.NoError(t, adapter.Price().UpsertPrice(ctx, price))
		user := stores.CreateUserWithOptions(t, adapter).User
		customer, err := payment.FindOrCreateUserCustomer(ctx, &user)
		require.NoError(t, err)

		// The deletion starts while Stripe is still creating the checkout.
		var created atomic.Bool
		closed := false
		client.ExpireOpenCheckoutSessionsFunc = func(context.Context, string) error {
			closed = created.Load()
			return nil
		}
		deleted := make(chan error, 1)
		client.CreatePointsCheckoutSessionFunc = func(context.Context, string, string, int64, string) (*stripe.CheckoutSession, error) {
			go func() { deleted <- deletion.DeleteUser(ctx, user.ID) }()
			assert.True(t, testdb.WaitUntilBlocked(t, db, 1))
			created.Store(true)
			return &stripe.CheckoutSession{URL: "https://checkout.example"}, nil
		}
		_, err = payment.CreatePointsCheckoutSession(ctx, user.ID, customer.ID, price.ID)
		require.NoError(t, err)

		// When the deletion looked for open checkouts, this one existed.
		require.NoError(t, <-deleted)
		assert.True(t, closed)
	})
}

// The mark in Stripe is what tells a past customer from a current one. A customer that Stripe
// doesn't have is skipped, because trying again can't help.
func TestDeletionService_MarkCustomerDeleted(t *testing.T) {
	t.Parallel()
	client := services.NewMockPaymentClient()
	deletion := services.NewDeletionService(nil, client, nil, nil)
	deletedAt := time.Date(2026, 12, 30, 12, 15, 0, 0, time.FixedZone("CET", 3600))

	// Stripe gets the time in UTC.
	var got map[string]string
	client.UpdateCustomerFunc = func(id string, params *stripe.CustomerUpdateParams) (*stripe.Customer, error) {
		assert.Equal(t, "cus_1", id)
		got = params.Metadata
		return &stripe.Customer{ID: id}, nil
	}
	require.NoError(t, deletion.MarkCustomerDeleted(t.Context(), "cus_1", deletedAt))
	assert.Equal(t, map[string]string{"deleted_at": "2026-12-30T11:15:00Z"}, got)

	// The customer was deleted in Stripe, which answers a change to it with a 400.
	client.UpdateCustomerFunc = func(string, *stripe.CustomerUpdateParams) (*stripe.Customer, error) {
		return nil, &stripe.Error{HTTPStatusCode: http.StatusBadRequest, Code: stripe.ErrorCodeResourceMissing, Param: "id"}
	}
	assert.NoError(t, deletion.MarkCustomerDeleted(t.Context(), "cus_1", deletedAt))

	// Any other error makes the job try again.
	client.UpdateCustomerFunc = func(string, *stripe.CustomerUpdateParams) (*stripe.Customer, error) {
		return nil, errors.New("timeout")
	}
	assert.Error(t, deletion.MarkCustomerDeleted(t.Context(), "cus_1", deletedAt))
}
