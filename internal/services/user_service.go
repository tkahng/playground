package services

import (
	"context"

	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/stores"
)

type UserService interface {
	// DeleteUser takes the user out of their teams, updates what those teams pay for, and
	// deletes the user. It fails if the user is the billing owner of a team.
	DeleteUser(ctx context.Context, userID uuid.UUID) error
}

type DbUserService struct {
	adapter        stores.StorageAdapterInterface
	teamService    TeamService
	paymentService PaymentService
}

var _ UserService = (*DbUserService)(nil)

func NewUserService(adapter stores.StorageAdapterInterface, teamService TeamService, paymentService PaymentService) UserService {
	return &DbUserService{
		adapter:        adapter,
		teamService:    teamService,
		paymentService: paymentService,
	}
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
			if err := s.paymentService.VerifyAndUpdateTeamSubscriptionQuantity(txCtx, teamID); err != nil {
				return err
			}
		}
		return nil
	})
}
