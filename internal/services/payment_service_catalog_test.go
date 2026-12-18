package services_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	stripe "github.com/stripe/stripe-go/v82"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
)

func catalogProduct(active bool, productType string) *models.StripeProduct {
	product := &models.StripeProduct{ID: "prod_catalog", Name: "Catalog", Active: active, Metadata: map[string]string{}}
	if productType != "" {
		product.Metadata[models.StripeProductTypeMetadataKey] = productType
	}
	return product
}

func catalogPrice(active bool, kind models.StripePricingType, metadata map[string]string) *models.StripePrice {
	if metadata == nil {
		metadata = map[string]string{}
	}
	return &models.StripePrice{ID: "price_catalog", ProductID: "prod_catalog", Active: active, Type: kind, Currency: "usd", Metadata: metadata}
}

func TestStripeService_CreateCheckoutSession_ChecksPriceAgainstProduct(t *testing.T) {
	const recurring, oneTime = models.StripePricingTypeRecurring, models.StripePricingTypeOneTime
	tests := []struct {
		name    string
		product *models.StripeProduct
		price   *models.StripePrice
		wantOk  bool
	}{
		{"type only on the product", catalogProduct(true, "subscription"), catalogPrice(true, recurring, nil), true},
		{"price's own type is ignored", catalogProduct(true, "subscription"), catalogPrice(true, recurring, map[string]string{"type": "points"}), true},
		{"type only on the price", catalogProduct(true, ""), catalogPrice(true, recurring, map[string]string{"type": "subscription"}), false},
		{"points product", catalogProduct(true, "points"), catalogPrice(true, recurring, map[string]string{"type": "subscription"}), false},
		{"one-time price", catalogProduct(true, "subscription"), catalogPrice(true, oneTime, nil), false},
		{"inactive product", catalogProduct(false, "subscription"), catalogPrice(true, recurring, nil), false},
		{"inactive price", catalogProduct(true, "subscription"), catalogPrice(false, recurring, nil), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
				adapter := stores.NewDbAdapterDecorators(db)
				client := services.NewMockPaymentClient()
				service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
				userInfo := stores.CreateUserWithOptions(t, adapter)
				customer := services.TestHelperCreateUserCustomer(t, service, &userInfo.User)
				require.NoError(t, adapter.Product().UpsertProduct(ctx, tt.product))
				require.NoError(t, adapter.Price().UpsertPrice(ctx, tt.price))
				calls := 0
				client.CreateCheckoutSessionFunc = func(string, string, int64, *int64) (*stripe.CheckoutSession, error) {
					calls++
					return &stripe.CheckoutSession{URL: "https://checkout.example"}, nil
				}

				_, err := service.CreateCheckoutSession(ctx, customer.ID, tt.price.ID)

				if tt.wantOk {
					assert.NoError(t, err)
					assert.Equal(t, 1, calls)
					return
				}
				assert.Error(t, err)
				assert.Zero(t, calls, "Stripe must not be called")
			})
		})
	}
}

func TestStripeService_CreatePointsCheckoutSession_ChecksPriceAgainstProduct(t *testing.T) {
	const recurring, oneTime = models.StripePricingTypeRecurring, models.StripePricingTypeOneTime
	points := map[string]string{"points_amount": "100"}
	tests := []struct {
		name    string
		product *models.StripeProduct
		price   *models.StripePrice
		wantOk  bool
	}{
		{"type only on the product", catalogProduct(true, "points"), catalogPrice(true, oneTime, points), true},
		{"price's own type is ignored", catalogProduct(true, "points"), catalogPrice(true, oneTime, map[string]string{"type": "subscription", "points_amount": "100"}), true},
		{"type only on the price", catalogProduct(true, ""), catalogPrice(true, oneTime, map[string]string{"type": "points", "points_amount": "100"}), false},
		{"subscription product", catalogProduct(true, "subscription"), catalogPrice(true, oneTime, map[string]string{"type": "points", "points_amount": "100"}), false},
		{"recurring price", catalogProduct(true, "points"), catalogPrice(true, recurring, points), false},
		{"missing points_amount", catalogProduct(true, "points"), catalogPrice(true, oneTime, nil), false},
		{"zero points_amount", catalogProduct(true, "points"), catalogPrice(true, oneTime, map[string]string{"points_amount": "0"}), false},
		{"points_amount is not a number", catalogProduct(true, "points"), catalogPrice(true, oneTime, map[string]string{"points_amount": "10.5"}), false},
		{"inactive product", catalogProduct(false, "points"), catalogPrice(true, oneTime, points), false},
		{"inactive price", catalogProduct(true, "points"), catalogPrice(false, oneTime, points), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
				adapter := stores.NewDbAdapterDecorators(db)
				client := services.NewMockPaymentClient()
				service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))
				require.NoError(t, adapter.Product().UpsertProduct(ctx, tt.product))
				require.NoError(t, adapter.Price().UpsertPrice(ctx, tt.price))
				var granted int64
				client.CreatePointsCheckoutSessionFunc = func(_, _ string, pointsAmount int64, _ string) (*stripe.CheckoutSession, error) {
					granted = pointsAmount
					return &stripe.CheckoutSession{URL: "https://checkout.example"}, nil
				}

				_, err := service.CreatePointsCheckoutSession(ctx, uuid.New(), "cus_test", tt.price.ID)

				if tt.wantOk {
					assert.NoError(t, err)
					assert.Equal(t, int64(100), granted)
					return
				}
				assert.Error(t, err)
				assert.Zero(t, granted, "Stripe must not be called")
			})
		})
	}
}

func TestStripeService_ProductWarnings(t *testing.T) {
	const recurring, oneTime = models.StripePricingTypeRecurring, models.StripePricingTypeOneTime
	points := map[string]string{"points_amount": "100"}
	tests := []struct {
		name    string
		product *models.StripeProduct
		price   *models.StripePrice
		want    string
	}{
		{"valid subscription", catalogProduct(true, "subscription"), catalogPrice(true, recurring, nil), ""},
		{"valid points", catalogProduct(true, "points"), catalogPrice(true, oneTime, points), ""},
		{"no type", catalogProduct(true, ""), catalogPrice(true, recurring, nil), "no type"},
		{"unknown type", catalogProduct(true, "point"), catalogPrice(true, oneTime, points), `"point"`},
		{"one-time subscription price", catalogProduct(true, "subscription"), catalogPrice(true, oneTime, nil), "price_catalog"},
		{"recurring points price", catalogProduct(true, "points"), catalogPrice(true, recurring, points), "price_catalog"},
		{"bad points_amount", catalogProduct(true, "points"), catalogPrice(true, oneTime, map[string]string{"points_amount": "-5"}), `"-5"`},
		{"inactive product", catalogProduct(false, ""), catalogPrice(true, recurring, nil), ""},
		{"inactive price", catalogProduct(true, "subscription"), catalogPrice(false, oneTime, nil), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			adapter := stores.NewAdapterDecorators()
			service := services.NewPaymentService(services.NewMockPaymentClient(), adapter, services.NewDbLedgerService(adapter))
			tt.product.Prices = []*models.StripePrice{tt.price}

			got := service.ProductWarnings(tt.product)

			if tt.want == "" {
				assert.Empty(t, got)
				return
			}
			require.Len(t, got, 1)
			assert.Contains(t, got[0], tt.want)
		})
	}
}
