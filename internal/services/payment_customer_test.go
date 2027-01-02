package services_test

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/types"
)

// A job can run long after it was queued. It creates no customer for someone who is gone or no
// longer verified, and it finishes instead of trying again.
func TestStripeService_EnsureCustomer_NothingToDo(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		unverified := stores.CreateUserWithOptions(t, adapter)

		assert.NoError(t, service.EnsureUserCustomer(ctx, uuid.New()), "deleted user")
		assert.NoError(t, service.EnsureUserCustomer(ctx, unverified.User.ID), "unverified user")
		assert.NoError(t, service.EnsureTeamCustomer(ctx, uuid.New()), "deleted team")
		assert.Empty(t, client.Customers)
	})
}

// A new team customer gets the email of the person who manages the team's billing, and not of
// another owner.
func TestStripeService_EnsureTeamCustomer_UsesBillingOwner(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))

		// The team has two owners, and only the second manages billing.
		newUser := func(email string) *models.User {
			user, err := adapter.User().CreateUser(ctx, &models.User{Email: email})
			require.NoError(t, err)
			return user
		}
		team, err := adapter.TeamGroup().CreateTeam(ctx, "My team", "my-team")
		require.NoError(t, err)
		for email, billing := range map[string]bool{"owner@example.com": false, "billing@example.com": true} {
			_, err := adapter.TeamMember().CreateTeamMember(ctx, &models.TeamMember{
				TeamID:           team.ID,
				UserID:           &newUser(email).ID,
				Role:             models.TeamMemberRoleOwner,
				HasBillingAccess: billing,
				Active:           true,
			})
			require.NoError(t, err)
		}

		// A repeated job finds the customer and creates no second one.
		require.NoError(t, service.EnsureTeamCustomer(ctx, team.ID))
		require.NoError(t, service.EnsureTeamCustomer(ctx, team.ID))

		require.Len(t, client.Customers, 1)
		assert.Equal(t, "billing@example.com", client.Customers[0].Email)
	})
}

// A slow answer from Stripe must not hold the lock and the database connection for long.
func TestStripeService_CreateCustomer_HasTimeLimit(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		client := &deadlineClient{MockPaymentClient: services.NewMockPaymentClient()}
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		user := stores.CreateUserWithOptions(t, adapter)

		_, err := service.CreateUserCustomer(ctx, &user.User)

		require.NoError(t, err)
		assert.WithinDuration(t, time.Now(), client.deadline, 20*time.Second)
	})
}

// deadlineClient remembers the time limit of the call that creates a customer.
type deadlineClient struct {
	*services.MockPaymentClient
	deadline time.Time
}

func (c *deadlineClient) CreateCustomer(ctx context.Context, email string, name *string, metadata *map[string]string) (*stripe.Customer, error) {
	c.deadline, _ = ctx.Deadline()
	return c.MockPaymentClient.CreateCustomer(ctx, email, name, metadata)
}

// Billing can be handed to another owner before the team has a customer. The job then creates
// it with the email of the new one.
func TestStripeService_RefreshCustomerBillingAccess_NoCustomerYet(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		owner := stores.CreateUserWithOptions(t, adapter)
		team := stores.CreateTeamAndMemberWithOptions(t, adapter, &owner.User)

		assert.NoError(t, service.RefreshCustomerBillingAccess(ctx, team.Team.ID))

		assert.Empty(t, client.Customers)
	})
}

// An admin can take back that a user is verified. They get no new customer then, but the one they
// have still follows their email.
func TestStripeService_EnsureUserCustomer_UnverifiedKeepsFollowing(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		user := stores.CreateUserWithOptions(t, adapter).User
		services.TestHelperCreateUserCustomer(t, service, &user)

		// The user isn't verified, and their email changes.
		require.Nil(t, user.EmailVerifiedAt)
		user.Email = "new@example.com"
		require.NoError(t, adapter.User().UpdateUser(ctx, &user))
		require.NoError(t, service.EnsureUserCustomer(ctx, user.ID))

		require.Len(t, client.Customers, 1)
		assert.Equal(t, "new@example.com", client.Customers[0].Email)
	})
}

// A customer that was deleted in Stripe can't be updated, and trying again can't help. So the
// job finishes, and our copy still gets the new name.
func TestStripeService_EnsureUserCustomer_MissingInStripe(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		user := stores.CreateUserWithOptions(t, adapter).User
		services.TestHelperCreateUserCustomer(t, service, &user)
		user.Name = types.Pointer("New name")
		require.NoError(t, adapter.User().UpdateUser(ctx, &user))

		// This is how Stripe answers a change to a deleted customer: with a 400, and not a 404.
		client.UpdateCustomerFunc = func(string, *stripe.CustomerUpdateParams) (*stripe.Customer, error) {
			return nil, &stripe.Error{HTTPStatusCode: http.StatusBadRequest, Code: stripe.ErrorCodeResourceMissing, Param: "id"}
		}
		require.NoError(t, service.EnsureUserCustomer(ctx, user.ID))

		saved, err := service.FindCustomerByUserId(ctx, user.ID)
		require.NoError(t, err)
		assert.Equal(t, user.Name, saved.Name)
	})
}

// Two changes can be sent at the same time. The second one waits for the first, so the older
// name can't reach Stripe last.
func TestStripeService_EnsureUserCustomer_NewestNameIsSentLast(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		client := services.NewMockPaymentClient()
		service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
		user := stores.CreateUserWithOptions(t, adapter).User
		services.TestHelperCreateUserCustomer(t, service, &user)
		rename := func(name string) {
			user.Name = &name
			require.NoError(t, adapter.User().UpdateUser(ctx, &user))
		}

		// Remember the names in the order in which Stripe gets them.
		var sent []string
		client.UpdateCustomerFunc = func(_ string, params *stripe.CustomerUpdateParams) (*stripe.Customer, error) {
			sent = append(sent, *params.Name)
			return nil, nil
		}

		// The first job reads the user twice: to see if they exist, and to get the name it sends.
		// Right after the second time, the user changes the name again and another job starts.
		var reads atomic.Int32
		second := make(chan error, 1)
		adapter.UserFunc.FindUserByIDFunc = func(ctx context.Context, id uuid.UUID) (*models.User, error) {
			found, err := adapter.UserFunc.Delegate.FindUserByID(ctx, id)
			if reads.Add(1) == 2 {
				rename("Second")
				go func() { second <- service.EnsureUserCustomer(t.Context(), user.ID) }()
				assert.True(t, testdb.WaitUntilBlocked(t, db, 1), "the second job waits")
			}
			return found, err
		}
		rename("First")
		require.NoError(t, service.EnsureUserCustomer(ctx, user.ID))
		require.GreaterOrEqual(t, reads.Load(), int32(2), "the second job was started")
		require.NoError(t, <-second)

		assert.Equal(t, []string{"First", "Second"}, sent)
		saved, err := service.FindCustomerByUserId(ctx, user.ID)
		require.NoError(t, err)
		assert.Equal(t, "Second", *saved.Name)
	})
}
