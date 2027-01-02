package services

import (
	"context"

	"github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/workers"
)

type UserService interface {
	// UpdateUser saves the user. A new email address ends all their sessions. A user who
	// becomes verified gets a Stripe customer. A new email or name is sent to Stripe by a job.
	UpdateUser(ctx context.Context, user *models.User) error
}

type DbUserService struct {
	adapter    stores.StorageAdapterInterface
	jobService JobService
}

var _ UserService = (*DbUserService)(nil)

func NewUserService(adapter stores.StorageAdapterInterface, jobService JobService) UserService {
	return &DbUserService{
		adapter:    adapter,
		jobService: jobService,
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
		verified := current.EmailVerifiedAt == nil && user.EmailVerifiedAt != nil
		emailChanged := current.Email != user.Email
		// For Stripe, no name and an empty one are the same.
		nameChanged := stripe.StringValue(current.Name) != stripe.StringValue(user.Name)
		if verified || emailChanged || nameChanged {
			if err := s.jobService.EnqueueCustomerJob(txCtx, &workers.CustomerJobArgs{UserID: &user.ID}); err != nil {
				return err
			}
		}
		if !emailChanged {
			return nil
		}
		// The customers of the teams they pay for have their email too. Without the lock, a team
		// whose billing they are just taking over would be missed and keep the old email.
		if err := s.adapter.User().LockUserAndTeamMembers(txCtx, user.ID); err != nil {
			return err
		}
		teamIDs, err := s.adapter.TeamMember().FindBillingOwnerTeamIDs(txCtx, user.ID)
		if err != nil {
			return err
		}
		for _, teamID := range teamIDs {
			if err := s.jobService.EnqueueCustomerJob(txCtx, &workers.CustomerJobArgs{TeamID: &teamID}); err != nil {
				return err
			}
		}
		return s.adapter.Token().DeleteRefreshTokens(txCtx, user.ID)
	})
}
