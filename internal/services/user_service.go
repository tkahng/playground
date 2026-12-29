package services

import (
	"context"

	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/workers"
)

type UserService interface {
	// DeleteUser takes the user out of their teams, updates what those teams pay for, and
	// deletes the user. It fails if the user is the billing owner of a team.
	DeleteUser(ctx context.Context, userID uuid.UUID) error
	// UpdateUser saves the user. A new email address ends all their sessions.
	UpdateUser(ctx context.Context, user *models.User) error
}

type DbUserService struct {
	adapter     stores.StorageAdapterInterface
	teamService TeamService
	jobService  JobService
}

var _ UserService = (*DbUserService)(nil)

func NewUserService(adapter stores.StorageAdapterInterface, teamService TeamService, jobService JobService) UserService {
	return &DbUserService{
		adapter:     adapter,
		teamService: teamService,
		jobService:  jobService,
	}
}

// UpdateUser implements UserService.
func (s *DbUserService) UpdateUser(ctx context.Context, user *models.User) error {
	return s.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		// A renewal locks the user too. After waiting for it, its new token is deleted as well.
		current, err := s.adapter.User().FindUserByIDForUpdate(txCtx, user.ID)
		if err != nil {
			return err
		}
		if current == nil {
			return shared.ErrUserNotFound
		}
		if err := s.adapter.User().UpdateUser(txCtx, user); err != nil {
			return err
		}
		if current.Email == user.Email {
			return nil
		}
		return s.adapter.Token().DeleteRefreshTokens(txCtx, user.ID)
	})
}

// DeleteUser implements UserService.
func (s *DbUserService) DeleteUser(ctx context.Context, userID uuid.UUID) error {
	return s.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		// Without the lock, the user could join a team or become a billing owner after the check.
		if err := s.adapter.User().LockUserAndTeamMembers(txCtx, userID); err != nil {
			return err
		}
		if err := s.teamService.EnsureUserIsNotBillingOwner(txCtx, userID); err != nil {
			return err
		}
		teamIDs, err := s.adapter.TeamMember().DeactivateTeamMembersByUserID(txCtx, userID)
		if err != nil {
			return err
		}
		if err := s.adapter.User().DeleteUser(txCtx, userID); err != nil {
			return err
		}
		for _, teamID := range teamIDs {
			if err := s.jobService.EnqueueTeamSeatsJob(txCtx, &workers.TeamSeatsJobArgs{TeamID: teamID}); err != nil {
				return err
			}
		}
		return nil
	})
}
