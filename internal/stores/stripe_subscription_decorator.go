package stores

import (
	"context"

	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/models"
)

type StripeSubscriptionStoreDecorator struct {
	Delegate                                   *DbSubscriptionStore
	CountSubscriptionsFunc                     func(ctx context.Context, filter *StripeSubscriptionListFilter) (int64, error)
	FindActiveSubscriptionByCustomerIdFunc     func(ctx context.Context, customerId string) (*models.StripeSubscription, error)
	FindActiveSubscriptionsByTeamIdsFunc       func(ctx context.Context, teamIds ...uuid.UUID) ([]*models.StripeSubscription, error)
	FindSubscriptionsWithPriceProductByIdsFunc func(ctx context.Context, subscriptionIds ...string) ([]*models.StripeSubscription, error)
	FindUnendedSubscriptionByCustomerIdFunc    func(ctx context.Context, customerId string) (*models.StripeSubscription, error)
	ListSubscriptionsFunc                      func(ctx context.Context, input *StripeSubscriptionListFilter) ([]*models.StripeSubscription, error)
	UpsertSubscriptionFunc                     func(ctx context.Context, sub *models.StripeSubscription) error
}

func (s *StripeSubscriptionStoreDecorator) Cleanup() {
	s.CountSubscriptionsFunc = nil
	s.FindActiveSubscriptionByCustomerIdFunc = nil
	s.FindActiveSubscriptionsByTeamIdsFunc = nil
	s.FindSubscriptionsWithPriceProductByIdsFunc = nil
	s.FindUnendedSubscriptionByCustomerIdFunc = nil
	s.ListSubscriptionsFunc = nil
	s.UpsertSubscriptionFunc = nil
}

// CountSubscriptions implements DbSubscriptionStoreInterface.
func (s *StripeSubscriptionStoreDecorator) CountSubscriptions(ctx context.Context, filter *StripeSubscriptionListFilter) (int64, error) {
	if s.CountSubscriptionsFunc != nil {
		return s.CountSubscriptionsFunc(ctx, filter)
	}
	if s.Delegate == nil {
		return 0, ErrDelegateNil
	}
	return s.Delegate.CountSubscriptions(ctx, filter)
}

// DeleteSubscriptionsByCustomerId implements DbSubscriptionStoreInterface.
func (s *StripeSubscriptionStoreDecorator) DeleteSubscriptionsByCustomerId(ctx context.Context, customerId string) error {
	if s.Delegate == nil {
		return ErrDelegateNil
	}
	return s.Delegate.DeleteSubscriptionsByCustomerId(ctx, customerId)
}

// FindActiveSubscriptionByCustomerId implements DbSubscriptionStoreInterface.
func (s *StripeSubscriptionStoreDecorator) FindActiveSubscriptionByCustomerId(ctx context.Context, customerId string) (*models.StripeSubscription, error) {
	if s.FindActiveSubscriptionByCustomerIdFunc != nil {
		return s.FindActiveSubscriptionByCustomerIdFunc(ctx, customerId)
	}
	if s.Delegate == nil {
		return nil, ErrDelegateNil
	}
	return s.Delegate.FindActiveSubscriptionByCustomerId(ctx, customerId)
}

// FindUnendedSubscriptionByCustomerId implements DbSubscriptionStoreInterface.
func (s *StripeSubscriptionStoreDecorator) FindUnendedSubscriptionByCustomerId(ctx context.Context, customerId string) (*models.StripeSubscription, error) {
	if s.FindUnendedSubscriptionByCustomerIdFunc != nil {
		return s.FindUnendedSubscriptionByCustomerIdFunc(ctx, customerId)
	}
	if s.Delegate == nil {
		return nil, ErrDelegateNil
	}
	return s.Delegate.FindUnendedSubscriptionByCustomerId(ctx, customerId)
}

// FindActiveSubscriptionsByTeamIds implements DbSubscriptionStoreInterface.
func (s *StripeSubscriptionStoreDecorator) FindActiveSubscriptionsByTeamIds(ctx context.Context, teamIds ...uuid.UUID) ([]*models.StripeSubscription, error) {
	if s.FindActiveSubscriptionsByTeamIdsFunc != nil {
		return s.FindActiveSubscriptionsByTeamIdsFunc(ctx, teamIds...)
	}
	if s.Delegate == nil {
		return nil, ErrDelegateNil
	}
	return s.Delegate.FindActiveSubscriptionsByTeamIds(ctx, teamIds...)
}

// FindSubscriptionsWithPriceProductByIds implements DbSubscriptionStoreInterface.
func (s *StripeSubscriptionStoreDecorator) FindSubscriptionsWithPriceProductByIds(ctx context.Context, subscriptionIds ...string) ([]*models.StripeSubscription, error) {
	if s.FindSubscriptionsWithPriceProductByIdsFunc != nil {
		return s.FindSubscriptionsWithPriceProductByIdsFunc(ctx, subscriptionIds...)
	}
	if s.Delegate == nil {
		return nil, ErrDelegateNil
	}
	return s.Delegate.FindSubscriptionsWithPriceProductByIds(ctx, subscriptionIds...)
}

// FindPlanTrialCustomerID implements DbSubscriptionStoreInterface.
func (s *StripeSubscriptionStoreDecorator) FindPlanTrialCustomerID(ctx context.Context, userID uuid.UUID) (string, error) {
	if s.Delegate == nil {
		return "", ErrDelegateNil
	}
	return s.Delegate.FindPlanTrialCustomerID(ctx, userID)
}

// SavePlanTrial implements DbSubscriptionStoreInterface.
func (s *StripeSubscriptionStoreDecorator) SavePlanTrial(ctx context.Context, userID uuid.UUID, customerID string) error {
	if s.Delegate == nil {
		return ErrDelegateNil
	}
	return s.Delegate.SavePlanTrial(ctx, userID, customerID)
}

// ListSubscriptions implements DbSubscriptionStoreInterface.
func (s *StripeSubscriptionStoreDecorator) ListSubscriptions(ctx context.Context, input *StripeSubscriptionListFilter) ([]*models.StripeSubscription, error) {
	if s.ListSubscriptionsFunc != nil {
		return s.ListSubscriptionsFunc(ctx, input)
	}
	if s.Delegate == nil {
		return nil, ErrDelegateNil
	}
	return s.Delegate.ListSubscriptions(ctx, input)
}

// UpsertSubscription implements DbSubscriptionStoreInterface.
func (s *StripeSubscriptionStoreDecorator) UpsertSubscription(ctx context.Context, sub *models.StripeSubscription) error {
	if s.UpsertSubscriptionFunc != nil {
		return s.UpsertSubscriptionFunc(ctx, sub)
	}
	if s.Delegate == nil {
		return ErrDelegateNil
	}
	return s.Delegate.UpsertSubscription(ctx, sub)
}

var _ DbSubscriptionStoreInterface = (*StripeSubscriptionStoreDecorator)(nil)
