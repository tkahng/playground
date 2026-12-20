package apis_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/types"
)

func seedCatalog(t testing.TB, app *core.BaseApp, productID string, prices map[string]bool) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, app.Adapter().Product().UpsertProduct(ctx, &models.StripeProduct{
		ID: productID, Active: true, Name: productID, Metadata: map[string]string{},
	}))
	for id, active := range prices {
		require.NoError(t, app.Adapter().Price().UpsertPrice(ctx, &models.StripePrice{
			ID: id, ProductID: productID, Active: active, UnitAmount: types.Pointer(int64(499)),
			Currency: "usd", Type: models.StripePricingTypeOneTime, Metadata: map[string]string{},
		}))
	}
}

// fakeStripeCatalog holds the current state of products and prices in Stripe.
type fakeStripeCatalog struct {
	products map[string]*stripe.Product
	prices   map[string]*stripe.Price
	// err, when set, is returned for every lookup.
	err error
}

// stubStripeCatalog makes the test payment client serve lookups from a catalog.
func stubStripeCatalog(t testing.TB, app core.App) *fakeStripeCatalog {
	t.Helper()
	catalog := &fakeStripeCatalog{products: map[string]*stripe.Product{}, prices: map[string]*stripe.Price{}}
	client := core.ExtractTestPaymentClient(t, app)
	client.FindProductByStripeIdFunc = func(id string) (*stripe.Product, error) {
		return lookupStripe(catalog.products, id, catalog.err)
	}
	client.FindPriceByStripeIdFunc = func(id string) (*stripe.Price, error) {
		return lookupStripe(catalog.prices, id, catalog.err)
	}
	return catalog
}

func lookupStripe[T any](objects map[string]*T, id string, err error) (*T, error) {
	if err != nil {
		// stripe-go returns a non-nil empty object next to an error.
		return new(T), err
	}
	if obj, ok := objects[id]; ok {
		return obj, nil
	}
	return new(T), &stripe.Error{
		HTTPStatusCode: http.StatusNotFound,
		Code:           stripe.ErrorCodeResourceMissing,
		Type:           stripe.ErrorTypeInvalidRequest,
		Msg:            "No such object: '" + id + "'",
	}
}

func (c *fakeStripeCatalog) addProduct(id, name string, active bool) {
	c.products[id] = &stripe.Product{ID: id, Name: name, Active: active}
}

func (c *fakeStripeCatalog) addPrice(id, productID string, active bool) {
	// Prices reference their product by ID only, as in a real response.
	c.prices[id] = &stripe.Price{
		ID: id, Product: &stripe.Product{ID: productID}, Active: active, UnitAmount: 499,
		Currency: stripe.CurrencyUSD, Type: stripe.PriceTypeOneTime,
	}
}

func productPayload(id, name string, active bool) map[string]any {
	return map[string]any{"id": id, "object": "product", "name": name, "active": active}
}

func pricePayload(id, productID string, active bool) map[string]any {
	return map[string]any{
		"id": id, "object": "price", "active": active, "product": productID,
		"currency": "usd", "type": "one_time", "unit_amount": 100,
	}
}

func findProduct(t testing.TB, app core.App, id string) *models.StripeProduct {
	t.Helper()
	got, err := app.Adapter().Product().FindProductById(context.Background(), id)
	require.NoError(t, err)
	return got
}

func findPrice(t testing.TB, app core.App, id string) *models.StripePrice {
	t.Helper()
	got, err := app.Adapter().Price().FindPrice(context.Background(), &stores.StripePriceFilter{Ids: []string{id}})
	require.NoError(t, err)
	return got
}

var (
	productEvents = []stripe.EventType{stripe.EventTypeProductCreated, stripe.EventTypeProductUpdated, stripe.EventTypeProductDeleted}
	priceEvents   = []stripe.EventType{stripe.EventTypePriceCreated, stripe.EventTypePriceUpdated, stripe.EventTypePriceDeleted}
)

// The payload is stale in these tests: whatever it says, the state in Stripe wins.
// This covers a late created event after the product was archived.
func TestStripeWebhook_ProductEvents_SaveCurrentState(t *testing.T) {
	t.Parallel()
	for _, event := range productEvents {
		t.Run(string(event), func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				testApi := setupWebhookTestApi(t, ctx, db)
				catalog := stubStripeCatalog(t, testApi.App)
				catalog.addProduct("prod_1", "current name", false)
				seedCatalog(t, testApi.App, "prod_1", nil)

				code := deliverWebhook(t, testApi, stripeEvent(t, event, productPayload("prod_1", "old name", true)))

				require.Equal(t, http.StatusNoContent, code)
				got := findProduct(t, testApi.App, "prod_1")
				require.NotNil(t, got)
				assert.Equal(t, "current name", got.Name)
				assert.False(t, got.Active)
			})
		})
	}
}

func TestStripeWebhook_PriceEvents_SaveCurrentState(t *testing.T) {
	t.Parallel()
	for _, event := range priceEvents {
		t.Run(string(event), func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				testApi := setupWebhookTestApi(t, ctx, db)
				catalog := stubStripeCatalog(t, testApi.App)
				catalog.addPrice("price_1", "prod_1", false)
				seedCatalog(t, testApi.App, "prod_1", map[string]bool{"price_1": true})

				code := deliverWebhook(t, testApi, stripeEvent(t, event, pricePayload("price_1", "prod_1", true)))

				require.Equal(t, http.StatusNoContent, code)
				got := findPrice(t, testApi.App, "price_1")
				require.NotNil(t, got)
				assert.Equal(t, types.Pointer(int64(499)), got.UnitAmount)
				assert.False(t, got.Active)
			})
		})
	}
}

// This covers the deleted events themselves and a late updated event after a delete.
func TestStripeWebhook_MissingInStripe_DeactivatesLocalRow(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := setupWebhookTestApi(t, ctx, db)
		stubStripeCatalog(t, testApi.App)

		for _, event := range productEvents {
			seedCatalog(t, testApi.App, "prod_1", nil)
			code := deliverWebhook(t, testApi, stripeEvent(t, event, productPayload("prod_1", "prod_1", true)))
			require.Equal(t, http.StatusNoContent, code, event)
			got := findProduct(t, testApi.App, "prod_1")
			require.NotNil(t, got, event)
			assert.False(t, got.Active, event)
			assert.Equal(t, "prod_1", got.Name, "only the active flag changes")
		}
		for _, event := range priceEvents {
			seedCatalog(t, testApi.App, "prod_1", map[string]bool{"price_1": true})
			code := deliverWebhook(t, testApi, stripeEvent(t, event, pricePayload("price_1", "prod_1", true)))
			require.Equal(t, http.StatusNoContent, code, event)
			got := findPrice(t, testApi.App, "price_1")
			require.NotNil(t, got, event)
			assert.False(t, got.Active, event)
		}
	})
}

// This covers a late created event after a delete of something we never stored.
func TestStripeWebhook_MissingInStripe_IgnoresUnknownIds(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := setupWebhookTestApi(t, ctx, db)
		stubStripeCatalog(t, testApi.App)

		for _, event := range productEvents {
			code := deliverWebhook(t, testApi, stripeEvent(t, event, productPayload("prod_unknown", "unknown", true)))
			assert.Equal(t, http.StatusNoContent, code, event)
			assert.Nil(t, findProduct(t, testApi.App, "prod_unknown"), event)
		}
		for _, event := range priceEvents {
			code := deliverWebhook(t, testApi, stripeEvent(t, event, pricePayload("price_unknown", "prod_unknown", true)))
			assert.Equal(t, http.StatusNoContent, code, event)
			assert.Nil(t, findPrice(t, testApi.App, "price_unknown"), event)
		}
	})
}

func TestStripeWebhook_StripeFailure_Returns500AndChangesNothing(t *testing.T) {
	t.Parallel()
	failures := map[string]error{
		"outage":       &stripe.Error{HTTPStatusCode: http.StatusServiceUnavailable, Type: stripe.ErrorTypeAPI, Msg: "internal detail"},
		"rate limit":   &stripe.Error{HTTPStatusCode: http.StatusTooManyRequests, Code: stripe.ErrorCodeRateLimit, Msg: "internal detail"},
		"bad api key":  &stripe.Error{HTTPStatusCode: http.StatusUnauthorized, Type: stripe.ErrorTypeInvalidRequest, Msg: "internal detail"},
		"network down": errors.New("internal detail"),
	}
	for name, failure := range failures {
		t.Run(name, func(t *testing.T) {
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				testApi := setupWebhookTestApi(t, ctx, db)
				stubStripeCatalog(t, testApi.App).err = failure
				seedCatalog(t, testApi.App, "prod_1", map[string]bool{"price_1": true})

				for _, event := range productEvents {
					resp := postWebhook(t, testApi, stripeEvent(t, event, productPayload("prod_1", "changed", false)))
					assert.Equal(t, http.StatusInternalServerError, resp.Code, event)
					assert.NotContains(t, resp.Body.String(), "internal detail")
				}
				for _, event := range priceEvents {
					resp := postWebhook(t, testApi, stripeEvent(t, event, pricePayload("price_1", "prod_1", false)))
					assert.Equal(t, http.StatusInternalServerError, resp.Code, event)
					assert.NotContains(t, resp.Body.String(), "internal detail")
				}

				product := findProduct(t, testApi.App, "prod_1")
				assert.True(t, product.Active)
				assert.Equal(t, "prod_1", product.Name)
				assert.True(t, findPrice(t, testApi.App, "price_1").Active)
			})
		})
	}
}

func TestStripeWebhook_PriceEvent_SavesMissingProductFirst(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := setupWebhookTestApi(t, ctx, db)
		catalog := stubStripeCatalog(t, testApi.App)
		catalog.addProduct("prod_1", "new product", true)
		catalog.addPrice("price_1", "prod_1", true)

		code := deliverWebhook(t, testApi, stripeEvent(t, stripe.EventTypePriceCreated, pricePayload("price_1", "prod_1", true)))

		require.Equal(t, http.StatusNoContent, code)
		product := findProduct(t, testApi.App, "prod_1")
		require.NotNil(t, product)
		assert.Equal(t, "new product", product.Name)
		price := findPrice(t, testApi.App, "price_1")
		require.NotNil(t, price)
		assert.Equal(t, "prod_1", price.ProductID)
	})
}

func TestStripeProductsWithPrices_HidesArchivedPrices(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		seedCatalog(t, testApi.App, "prod_storefront", map[string]bool{
			"price_storefront_active":   true,
			"price_storefront_archived": false,
		})

		resp := testApi.TestApi.Get("/stripe/products?per_page=100")
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())

		var body struct {
			Data []struct {
				ID     string `json:"id"`
				Prices []struct {
					ID string `json:"id"`
				} `json:"prices"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))

		var priceIDs []string
		found := false
		for _, p := range body.Data {
			if p.ID != "prod_storefront" {
				continue
			}
			found = true
			for _, pr := range p.Prices {
				priceIDs = append(priceIDs, pr.ID)
			}
		}
		require.True(t, found, "product should be listed: %s", resp.Body.String())
		assert.Equal(t, []string{"price_storefront_active"}, priceIDs)
	})
}

func TestAdminStripeProducts_WarnsAboutMislabelledProducts(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		core.CreateProductsAndPrices(t, testApi.App)
		seedCatalog(t, testApi.App, "prod_no_type", map[string]bool{"price_no_type": true})
		admin := core.CreateUserWithOptions(t, testApi.App, core.UserWithPermission(shared.PermissionNameAdmin))

		resp := testApi.TestApi.Get(
			"/admin/products?per_page=100&expand=prices",
			core.CreateTokenHeader(t, testApi.App, admin.User.Email),
		)
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())

		var body apis.ApiPaginatedResponse[*apis.StripeProduct]
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
		warnings := map[string][]string{}
		for _, p := range body.Data {
			warnings[p.ID] = p.Warnings
		}
		assert.Empty(t, warnings[services.ProProduct.ID])
		require.Len(t, warnings["prod_no_type"], 1)
		assert.Contains(t, warnings["prod_no_type"][0], "no type")
	})
}
