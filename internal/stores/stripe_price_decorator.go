package stores

import (
	"context"

	"github.com/tkahng/playground/internal/models"
)

type StripePriceStoreDecorator struct {
	Delegate        *DbPriceStore
	ListPricesFunc  func(ctx context.Context, input *StripePriceFilter) ([]*models.StripePrice, error)
	UpsertPriceFunc func(ctx context.Context, price *models.StripePrice) error
}

// LoadPricesByProductIds implements DbPriceStoreInterface.
func (s *StripePriceStoreDecorator) LoadPricesByProductIds(ctx context.Context, productIds ...string) ([][]*models.StripePrice, error) {
	if s.Delegate == nil {
		return nil, ErrDelegateNil
	}
	return s.Delegate.LoadPricesByProductIds(ctx, productIds...)
}

// LoadActivePricesByProductIds implements DbPriceStoreInterface.
func (s *StripePriceStoreDecorator) LoadActivePricesByProductIds(ctx context.Context, productIds ...string) ([][]*models.StripePrice, error) {
	if s.Delegate == nil {
		return nil, ErrDelegateNil
	}
	return s.Delegate.LoadActivePricesByProductIds(ctx, productIds...)
}

func (s *StripePriceStoreDecorator) Cleanup() {
	s.ListPricesFunc = nil
	s.UpsertPriceFunc = nil
}

// CountPrices implements DbPriceStoreInterface.
func (s *StripePriceStoreDecorator) CountPrices(ctx context.Context, filter *StripePriceFilter) (int64, error) {
	if s.Delegate == nil {
		return 0, ErrDelegateNil
	}
	return s.Delegate.CountPrices(ctx, filter)
}

// FindPrice implements DbPriceStoreInterface.
func (s *StripePriceStoreDecorator) FindPrice(ctx context.Context, filter *StripePriceFilter) (*models.StripePrice, error) {
	if s.Delegate == nil {
		return nil, ErrDelegateNil
	}
	return s.Delegate.FindPrice(ctx, filter)
}

// ListPrices implements DbPriceStoreInterface.
func (s *StripePriceStoreDecorator) ListPrices(ctx context.Context, input *StripePriceFilter) ([]*models.StripePrice, error) {
	if s.ListPricesFunc != nil {
		return s.ListPricesFunc(ctx, input)
	}
	if s.Delegate == nil {
		return nil, ErrDelegateNil
	}
	return s.Delegate.ListPrices(ctx, input)
}

// UpsertPrice implements DbPriceStoreInterface.
func (s *StripePriceStoreDecorator) UpsertPrice(ctx context.Context, price *models.StripePrice) error {
	if s.UpsertPriceFunc != nil {
		return s.UpsertPriceFunc(ctx, price)
	}
	if s.Delegate == nil {
		return ErrDelegateNil
	}
	return s.Delegate.UpsertPrice(ctx, price)
}

var _ DbPriceStoreInterface = (*StripePriceStoreDecorator)(nil)
