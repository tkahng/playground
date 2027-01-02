package services

import (
	"context"

	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/workers"
)

type UserService interface {
	// UpdateUser saves the user. A new email address ends all their sessions. A user who
	// becomes verified gets a Stripe customer.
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
		if current.EmailVerifiedAt == nil && user.EmailVerifiedAt != nil {
			if err := s.jobService.EnqueueCustomerJob(txCtx, &workers.CustomerJobArgs{UserID: &user.ID}); err != nil {
				return err
			}
		}
		if current.Email == user.Email {
			return nil
		}
		return s.adapter.Token().DeleteRefreshTokens(txCtx, user.ID)
	})
}
