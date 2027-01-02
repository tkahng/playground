package services_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/jobs"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

func TestTeamService_ProcessSlug_FirstAvailable(t *testing.T) {
	t.Parallel()
	adapterDecorator := stores.NewAdapterDecorators()
	service := services.NewTeamService(adapterDecorator, nil)

	ctx := context.Background()
	adapterDecorator.TeamGroupFunc.FindTeamBySlugFunc = func(ctx context.Context, slug string) (*models.Team, error) {
		return nil, nil
	}

	result, err := service.ProcessSlug(ctx, "My Team")
	assert.NoError(t, err)
	assert.Equal(t, "my-team", result)
}

func TestTeamService_ProcessSlug_NumericSuffixOnConflict(t *testing.T) {
	t.Parallel()
	adapterDecorator := stores.NewAdapterDecorators()
	service := services.NewTeamService(adapterDecorator, nil)

	ctx := context.Background()
	adapterDecorator.TeamGroupFunc.FindTeamBySlugFunc = func(ctx context.Context, slug string) (*models.Team, error) {
		// base slug is taken; my-team-1 is also taken; my-team-2 is free
		if slug == "my-team" || slug == "my-team-1" {
			return &models.Team{Slug: slug}, nil
		}
		return nil, nil
	}

	result, err := service.ProcessSlug(ctx, "My Team")
	assert.NoError(t, err)
	assert.Equal(t, "my-team-2", result)
}

func TestTeamService_ProcessSlug_DBError(t *testing.T) {
	t.Parallel()
	adapterDecorator := stores.NewAdapterDecorators()
	service := services.NewTeamService(adapterDecorator, nil)

	ctx := context.Background()
	expectedErr := errors.New("db error")
	adapterDecorator.TeamGroupFunc.FindTeamBySlugFunc = func(ctx context.Context, slug string) (*models.Team, error) {
		return nil, expectedErr
	}

	result, err := service.ProcessSlug(ctx, "My Team")
	assert.Empty(t, result)
	assert.Equal(t, expectedErr, err)
}

func TestTeamService_ProcessSlug_SpecialCharsOnlyFallsBackToUUID(t *testing.T) {
	t.Parallel()
	adapterDecorator := stores.NewAdapterDecorators()
	service := services.NewTeamService(adapterDecorator, nil)

	ctx := context.Background()
	adapterDecorator.TeamGroupFunc.FindTeamBySlugFunc = func(ctx context.Context, slug string) (*models.Team, error) {
		return nil, nil
	}

	// "!!!" produces an empty slug from NewSlug; service should fall back to a UUID
	result, err := service.ProcessSlug(ctx, "!!!")
	assert.NoError(t, err)
	assert.NotEmpty(t, result)
	_, parseErr := uuid.Parse(result)
	assert.NoError(t, parseErr, "fallback slug should be a valid UUID")
}

func TestTeamService_ProcessSlug_ExhaustedSuffixes(t *testing.T) {
	t.Parallel()
	adapterDecorator := stores.NewAdapterDecorators()
	service := services.NewTeamService(adapterDecorator, nil)

	ctx := context.Background()
	// every candidate is taken
	adapterDecorator.TeamGroupFunc.FindTeamBySlugFunc = func(ctx context.Context, slug string) (*models.Team, error) {
		return &models.Team{Slug: slug}, nil
	}

	result, err := service.ProcessSlug(ctx, "My Team")
	assert.Empty(t, result)
	assert.EqualError(t, err, "cannot generate unique team slug")
}

func TestTeamService_CreateTeam_DBError(t *testing.T) {
	t.Parallel()
	adapterDecorator := stores.NewAdapterDecorators()
	service := services.NewTeamService(adapterDecorator, nil)

	ctx := context.Background()
	name := "Test Team"
	userID := uuid.New()

	expectedErr := errors.New("db error")
	adapterDecorator.UserFunc.FindUserByIDFunc = func(ctx context.Context, userID uuid.UUID) (*models.User, error) {
		return &models.User{ID: userID}, nil
	}
	adapterDecorator.TeamGroupFunc.FindTeamBySlugFunc = func(ctx context.Context, slug string) (*models.Team, error) {
		return nil, expectedErr
	}

	teamInfo, err := service.CreateTeamWithOwner(ctx, name, userID)
	assert.Nil(t, teamInfo)
	assert.Equal(t, expectedErr, err)
}

func TestTeamService_CreateTeam_CreateTeamWithOwnerMemberError(t *testing.T) {
	t.Parallel()
	adapterDecorator := stores.NewAdapterDecorators()
	service := services.NewTeamService(adapterDecorator, nil)

	ctx := context.Background()
	name := "Test Team"
	userID := uuid.New()

	expectedErr := errors.New("create team error")

	adapterDecorator.UserFunc.FindUserByIDFunc = func(ctx context.Context, userID uuid.UUID) (*models.User, error) {
		return &models.User{ID: userID}, nil
	}
	adapterDecorator.TeamGroupFunc.FindTeamBySlugFunc = func(ctx context.Context, slug string) (*models.Team, error) {
		return nil, nil
	}
	adapterDecorator.TeamGroupFunc.CreateTeamFunc = func(ctx context.Context, name, slug string) (*models.Team, error) {
		return nil, expectedErr
	}

	teamInfo, err := service.CreateTeamWithOwner(ctx, name, userID)
	assert.Nil(t, teamInfo)
	assert.Equal(t, expectedErr, err)
}

// A rename that can't be saved returns the error, and queues no job for Stripe.
func TestTeamService_UpdateTeam_Error(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		service := services.NewTeamService(adapter, services.NewJobService(jobs.NewDbJobManager(db)))
		team, err := adapter.TeamGroup().CreateTeam(ctx, "My team", "my-team")
		require.NoError(t, err)

		// Saving the new name fails.
		expectedErr := errors.New("update error")
		adapter.TeamGroupFunc.UpdateTeamFunc = func(context.Context, uuid.UUID, string) (*models.Team, error) {
			return nil, expectedErr
		}
		updated, err := service.UpdateTeam(ctx, team.ID, "Updated team")

		assert.Nil(t, updated)
		assert.ErrorIs(t, err, expectedErr)
		var queued int
		require.NoError(t, db.QueryRow(ctx, "SELECT count(*) FROM app.jobs").Scan(&queued))
		assert.Zero(t, queued)
	})
}

// A team can be deleted while someone renames it.
func TestTeamService_UpdateTeam_TeamNotFound(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		service := services.NewTeamService(stores.NewDbAdapterDecorators(db), services.NewJobService(jobs.NewDbJobManager(db)))

		team, err := service.UpdateTeam(ctx, uuid.New(), "Updated team")

		assert.Nil(t, team)
		assert.EqualError(t, err, "team not found")
	})
}
