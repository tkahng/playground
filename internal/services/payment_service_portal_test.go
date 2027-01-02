package services_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	stripe "github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
)

func setupPortalTest(t *testing.T, products []*models.StripeProduct, prices []*models.StripePrice) (*services.MockPaymentClient, services.PaymentService, *[][]*stripe.BillingPortalConfigurationCreateFeaturesSubscriptionUpdateProductParams) {
	t.Helper()
	adapter := stores.NewAdapterDecorators()
	client := services.NewMockPaymentClient()
	service := services.NewPaymentService(client, adapter, services.NewDbLedgerService(adapter))

	adapter.TeamGroupFunc.FindTeamByStripeCustomerIdFunc = func(ctx context.Context, stripeCustomerId string) (*models.Team, error) {
		return &models.Team{Slug: "team-slug"}, nil
	}
	adapter.SubscriptionFunc.FindUnendedSubscriptionByCustomerIdFunc = func(ctx context.Context, customerId string) (*models.StripeSubscription, error) {
		return &models.StripeSubscription{ID: "sub_123"}, nil
	}
	adapter.ProductFunc.ListProductsFunc = func(ctx context.Context, input *stores.StripeProductFilter) ([]*models.StripeProduct, error) {
		return products, nil
	}
	adapter.PriceFunc.ListPricesFunc = func(ctx context.Context, input *stores.StripePriceFilter) ([]*models.StripePrice, error) {
		return prices, nil
	}
	client.ConfigFunc = func() *conf.StripeConfig {
		return &conf.StripeConfig{StripeAppUrl: "http://localhost"}
	}
	calls := &[][]*stripe.BillingPortalConfigurationCreateFeaturesSubscriptionUpdateProductParams{}
	client.CreatePortalConfigurationFunc = func(input ...*stripe.BillingPortalConfigurationCreateFeaturesSubscriptionUpdateProductParams) (string, error) {
		*calls = append(*calls, input)
		return "bpc_123", nil
	}
	client.CreateBillingPortalSessionFunc = func(customerId string, configurationId string, retunrUrl string) (*stripe.BillingPortalSession, error) {
		return &stripe.BillingPortalSession{URL: "https://billing.example/session"}, nil
	}
	return client, service, calls
}

func TestStripeService_CreateBillingPortalSession_SkipsPlansWithoutActivePrices(t *testing.T) {
	t.Parallel()
	products := []*models.StripeProduct{{ID: "prod_pro"}, {ID: "prod_empty"}}
	prices := []*models.StripePrice{
		{ID: "price_month", ProductID: "prod_pro"},
		{ID: "price_year", ProductID: "prod_pro"},
	}
	_, service, calls := setupPortalTest(t, products, prices)

	url, err := service.CreateBillingPortalSession(context.Background(), "cus_123")

	require.NoError(t, err)
	assert.Equal(t, "https://billing.example/session", url)
	require.Len(t, *calls, 1)
	sent := (*calls)[0]
	require.Len(t, sent, 1, "a plan with no active prices must not be sent to Stripe")
	assert.Equal(t, "prod_pro", *sent[0].Product)
	require.Len(t, sent[0].Prices, 2)
	assert.Equal(t, "price_month", *sent[0].Prices[0])
	assert.Equal(t, "price_year", *sent[0].Prices[1])
}

func TestStripeService_CreateBillingPortalSession_NoPlansWithActivePrices(t *testing.T) {
	t.Parallel()
	products := []*models.StripeProduct{{ID: "prod_empty"}}
	_, service, calls := setupPortalTest(t, products, nil)

	url, err := service.CreateBillingPortalSession(context.Background(), "cus_123")

	require.NoError(t, err)
	assert.Equal(t, "https://billing.example/session", url)
	require.Len(t, *calls, 1)
	assert.Empty(t, (*calls)[0], "no plans should be offered for switching")
}
