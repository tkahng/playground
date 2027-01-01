package services_test

import (
	"context"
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
