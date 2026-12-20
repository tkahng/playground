package services_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/jobs"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/types"
	"github.com/tkahng/playground/internal/workers"
)

func TestUserService_DeleteUser_DuringTeamChange(t *testing.T) {
	t.Parallel()
	// deleteDuring starts the deletion while change is done but not committed yet.
	deleteDuring := func(t *testing.T, ctx context.Context, adapter *stores.StorageAdapterDecorator, service services.UserService, userID uuid.UUID, change func(txCtx context.Context) error) error {
		deleted := make(chan error, 1)
		require.NoError(t, adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
			if err := change(txCtx); err != nil {
				return err
			}
			go func() { deleted <- service.DeleteUser(ctx, userID) }()
			// Give the deletion time to check the teams before this change commits.
			time.Sleep(300 * time.Millisecond)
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
			service := services.NewUserService(adapter, services.NewTeamService(adapter), jobService)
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

			err := deleteDuring(t, ctx, adapter, service, user.ID, func(txCtx context.Context) error {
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
			service := services.NewUserService(adapter, services.NewTeamService(adapter), services.NewJobService(jobs.NewDbJobManager(db)))
			owner := stores.CreateUserWithOptions(t, adapter)
			team := stores.CreateTeamAndMemberWithOptions(t, adapter, &owner.User).Team
			user := stores.CreateUser(adapter, ctx, "new-owner@example.com")
			member := stores.CreateTeamMember(adapter, ctx, &team, user, models.TeamMemberRoleOwner, false)

			err := deleteDuring(t, ctx, adapter, service, user.ID, func(txCtx context.Context) error {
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
