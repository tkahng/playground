package stores

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/models"
)

type CustomerStoreDecorator struct {
	Delegate                  *DbCustomerStore
	FindCustomerFunc          func(ctx context.Context, filter *StripeCustomerFilter) (*models.StripeCustomer, error)
	FindCustomerForUpdateFunc func(ctx context.Context, filter *StripeCustomerFilter) (*models.StripeCustomer, error)
}

// UpdateCustomer implements [DbCustomerStoreInterface].
func (c *CustomerStoreDecorator) UpdateCustomer(ctx context.Context, customer *models.StripeCustomer) (*models.StripeCustomer, error) {
	if c.Delegate == nil {
		return nil, fmt.Errorf("Customer store decorator %w", ErrDelegateNil)
	}
	return c.Delegate.UpdateCustomer(ctx, customer)
}

func (c *CustomerStoreDecorator) Cleanup() {
	c.FindCustomerFunc = nil
	c.FindCustomerForUpdateFunc = nil
}

// CreateCustomer implements DbCustomerStoreInterface.
func (c *CustomerStoreDecorator) CreateCustomer(ctx context.Context, customer *models.StripeCustomer) (*models.StripeCustomer, error) {
	if c.Delegate == nil {
		return nil, ErrDelegateNil
	}
	return c.Delegate.CreateCustomer(ctx, customer)
}

// FindCustomer implements DbCustomerStoreInterface.
func (c *CustomerStoreDecorator) FindCustomer(ctx context.Context, customer *StripeCustomerFilter) (*models.StripeCustomer, error) {
	if c.FindCustomerFunc != nil {
		return c.FindCustomerFunc(ctx, customer)
	}
	if c.Delegate == nil {
		return nil, ErrDelegateNil
	}
	return c.Delegate.FindCustomer(ctx, customer)
}

// FindCustomerForUpdate implements DbCustomerStoreInterface.
func (c *CustomerStoreDecorator) FindCustomerForUpdate(ctx context.Context, filter *StripeCustomerFilter) (*models.StripeCustomer, error) {
	if c.FindCustomerForUpdateFunc != nil {
		return c.FindCustomerForUpdateFunc(ctx, filter)
	}
	if c.Delegate == nil {
		return nil, ErrDelegateNil
	}
	return c.Delegate.FindCustomerForUpdate(ctx, filter)
}

// ListCustomers implements DbCustomerStoreInterface.
func (c *CustomerStoreDecorator) ListCustomers(ctx context.Context, input *StripeCustomerFilter) ([]*models.StripeCustomer, error) {
	if c.Delegate == nil {
		return nil, ErrDelegateNil
	}
	return c.Delegate.ListCustomers(ctx, input)
}

var _ DbCustomerStoreInterface = (*CustomerStoreDecorator)(nil)

// LockCustomerOwner implements DbCustomerStoreInterface.
func (c *CustomerStoreDecorator) LockCustomerOwner(ctx context.Context, ownerID uuid.UUID) error {
	if c.Delegate == nil {
		return ErrDelegateNil
	}
	return c.Delegate.LockCustomerOwner(ctx, ownerID)
}
