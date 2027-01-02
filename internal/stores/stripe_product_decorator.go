package stores

import (
	"context"

	"github.com/tkahng/playground/internal/models"
)

type StripeProductStoreDecorator struct {
	Delegate          *DbProductStore
	ListProductsFunc  func(ctx context.Context, input *StripeProductFilter) ([]*models.StripeProduct, error)
	UpsertProductFunc func(ctx context.Context, product *models.StripeProduct) error
}

func (s *StripeProductStoreDecorator) Cleanup() {
	s.ListProductsFunc = nil
	s.UpsertProductFunc = nil
}

// CountProducts implements DbProductStoreInterface.
func (s *StripeProductStoreDecorator) CountProducts(ctx context.Context, filter *StripeProductFilter) (int64, error) {
	if s.Delegate == nil {
		return 0, ErrDelegateNil
	}
	return s.Delegate.CountProducts(ctx, filter)
}

// FindProduct implements DbProductStoreInterface.
func (s *StripeProductStoreDecorator) FindProduct(ctx context.Context, filter *StripeProductFilter) (*models.StripeProduct, error) {
	if s.Delegate == nil {
		return nil, ErrDelegateNil
	}
	return s.Delegate.FindProduct(ctx, filter)
}

// FindProductById implements DbProductStoreInterface.
func (s *StripeProductStoreDecorator) FindProductById(ctx context.Context, productId string) (*models.StripeProduct, error) {
	if s.Delegate == nil {
		return nil, ErrDelegateNil
	}
	return s.Delegate.FindProductById(ctx, productId)
}

// ListProducts implements DbProductStoreInterface.
func (s *StripeProductStoreDecorator) ListProducts(ctx context.Context, input *StripeProductFilter) ([]*models.StripeProduct, error) {
	if s.ListProductsFunc != nil {
		return s.ListProductsFunc(ctx, input)
	}
	if s.Delegate == nil {
		return nil, ErrDelegateNil
	}
	return s.Delegate.ListProducts(ctx, input)
}

// UpsertProduct implements DbProductStoreInterface.
func (s *StripeProductStoreDecorator) UpsertProduct(ctx context.Context, product *models.StripeProduct) error {
	if s.UpsertProductFunc != nil {
		return s.UpsertProductFunc(ctx, product)
	}
	if s.Delegate == nil {
		return ErrDelegateNil
	}
	return s.Delegate.UpsertProduct(ctx, product)
}

var _ DbProductStoreInterface = (*StripeProductStoreDecorator)(nil)
