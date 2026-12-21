package services_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/jobs"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/workers"
)

func TestInvitationService_CheckValidInvitation_ValidFutureExpiry(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	userID := uuid.New()
	adapter := stores.NewAdapterDecorators()
	service := services.NewInvitationService(adapter, conf.EnvConfig{}, nil)

	adapter.TeamInvitationFunc.FindInvitationByTokenFunc = func(ctx context.Context, token string) (*models.TeamInvitation, error) {
		return &models.TeamInvitation{
			Token:     token,
			Email:     "invitee@example.com",
			Status:    models.TeamInvitationStatusPending,
			ExpiresAt: time.Now().Add(time.Hour),
		}, nil
	}
	adapter.UserFunc.FindUserByIDFunc = func(ctx context.Context, id uuid.UUID) (*models.User, error) {
		assert.Equal(t, userID, id)
		return &models.User{
			ID:    id,
			Email: "invitee@example.com",
		}, nil
	}

	valid, err := service.CheckValidInvitation(ctx, userID, "valid-token")

	assert.NoError(t, err)
	assert.True(t, valid)
}

func TestInvitationService_CheckValidInvitation_ExpiredInvitation(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	userID := uuid.New()
	adapter := stores.NewAdapterDecorators()
	service := services.NewInvitationService(adapter, conf.EnvConfig{}, nil)

	adapter.TeamInvitationFunc.FindInvitationByTokenFunc = func(ctx context.Context, token string) (*models.TeamInvitation, error) {
		return &models.TeamInvitation{
			Token:     token,
			Email:     "invitee@example.com",
			Status:    models.TeamInvitationStatusPending,
			ExpiresAt: time.Now().Add(-time.Hour),
		}, nil
	}
	adapter.UserFunc.FindUserByIDFunc = func(ctx context.Context, id uuid.UUID) (*models.User, error) {
		return &models.User{
			ID:    id,
			Email: "invitee@example.com",
		}, nil
	}

	valid, err := service.CheckValidInvitation(ctx, userID, "expired-token")

	assert.False(t, valid)
	assert.EqualError(t, err, "invitation is expired")
}

func TestInvitationService_AcceptInvitation_FailedSaveLeavesNoSeatJob(t *testing.T) {
	t.Parallel()
	// Separate connections, so a job saved outside the transaction would stay.
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		jobService := services.NewJobServiceDecorator(jobs.NewDbJobManager(db))
		service := services.NewInvitationService(adapter, conf.EnvConfig{}, jobService)
		owner := stores.CreateUserWithOptions(t, adapter)
		team := stores.CreateTeamAndMemberWithOptions(t, adapter, &owner.User)
		invitee := stores.CreateUser(adapter, ctx, "invitee@example.com")
		verifiedAt := time.Now()
		invitee.EmailVerifiedAt = &verifiedAt
		require.NoError(t, adapter.User().UpdateUser(ctx, invitee))
		require.NoError(t, adapter.TeamInvitation().CreateInvitation(ctx, &models.TeamInvitation{
			TeamID:          team.Team.ID,
			InviterMemberID: team.Member.ID,
			Email:           invitee.Email,
			Role:            models.TeamMemberRoleMember,
			Token:           "token",
			Status:          models.TeamInvitationStatusPending,
			ExpiresAt:       time.Now().Add(time.Hour),
		}))
		jobService.EnqueueTeamMemberAddedJobFunc = func(context.Context, *workers.NewMemberNotificationJobArgs) error {
			return errors.New("save failed")
		}

		assert.ErrorContains(t, service.AcceptInvitation(ctx, invitee.ID, "token"), "save failed")

		var jobCount int
		require.NoError(t, db.QueryRow(ctx, "SELECT count(*) FROM app.jobs").Scan(&jobCount))
		assert.Zero(t, jobCount)
		members, err := adapter.TeamMember().CountTeamMembers(ctx, &stores.TeamMemberFilter{TeamIds: []uuid.UUID{team.Team.ID}})
		require.NoError(t, err)
		assert.Equal(t, int64(1), members)
	})
}
