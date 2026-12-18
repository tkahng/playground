package apis_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v82"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/shared"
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

func sendWebhook(t *testing.T, testApi *apis.TestApi, name string, eventType stripe.EventType, data any, after func(t testing.TB, app *core.BaseApp)) {
	t.Helper()
	payload := stripeEvent(t, eventType, data)
	sig := signWebhook(t, payload, testWebhookSecret)
	sc := &apis.ApiScenario{
		Name:           name,
		Method:         http.MethodPost,
		URL:            "/stripe/webhook",
		ExpectedStatus: http.StatusNoContent,
		TestAppFactory: func(t testing.TB) *apis.TestApi { return testApi },
		BeforeTestFunc: func(t testing.TB, _ *core.BaseApp, sc *apis.ApiScenario) {
			sc.Headers = []string{"Stripe-Signature: " + sig}
			sc.Body = bytes.NewReader(payload)
		},
		AfterTestFunc: func(t testing.TB, app *core.BaseApp, _ *apis.ApiScenario, _ *httptest.ResponseRecorder) {
			if after != nil {
				after(t, app)
			}
		},
	}
	sc.Test(t)
}

func TestStripeWebhook_ProductDeleted_DeactivatesProduct(t *testing.T) {
	database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := setupWebhookTestApi(t, ctx, db)
		seedCatalog(t, testApi.App, "prod_deleted_1", nil)

		product := stripe.Product{ID: "prod_deleted_1", Name: "prod_deleted_1", Deleted: true, Metadata: map[string]string{}}
		sendWebhook(t, testApi, "product.deleted marks the product inactive", stripe.EventTypeProductDeleted, product,
			func(t testing.TB, app *core.BaseApp) {
				got, err := app.Adapter().Product().FindProductById(context.Background(), "prod_deleted_1")
				require.NoError(t, err)
				require.NotNil(t, got)
				assert.False(t, got.Active)
			})
	})
}

func TestStripeWebhook_PriceDeleted_DeactivatesPrice(t *testing.T) {
	database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := setupWebhookTestApi(t, ctx, db)
		seedCatalog(t, testApi.App, "prod_price_deleted", map[string]bool{"price_deleted_1": true})

		price := map[string]any{
			"id": "price_deleted_1", "object": "price", "deleted": true, "active": true,
			"product": "prod_price_deleted", "currency": "usd", "type": "one_time",
			"unit_amount": 499, "metadata": map[string]string{},
		}
		sendWebhook(t, testApi, "price.deleted marks the price inactive", stripe.EventTypePriceDeleted, price,
			func(t testing.TB, app *core.BaseApp) {
				got, err := app.Adapter().Price().LoadPricesByIds(context.Background(), "price_deleted_1")
				require.NoError(t, err)
				require.Len(t, got, 1)
				require.NotNil(t, got[0])
				assert.False(t, got[0].Active)
			})
	})
}

func TestStripeWebhook_ProductDeleted_UnknownProduct_Returns204(t *testing.T) {
	database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := setupWebhookTestApi(t, ctx, db)

		product := stripe.Product{ID: "prod_never_seen", Name: "never seen", Deleted: true, Metadata: map[string]string{}}
		sendWebhook(t, testApi, "product.deleted for an unknown product is accepted", stripe.EventTypeProductDeleted, product,
			func(t testing.TB, app *core.BaseApp) {
				got, err := app.Adapter().Product().FindProductById(context.Background(), "prod_never_seen")
				require.NoError(t, err)
				assert.Nil(t, got, "an unknown deleted product should not be inserted")
			})
	})
}

func TestStripeWebhook_PriceDeleted_UnknownPrice_Returns204(t *testing.T) {
	database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := setupWebhookTestApi(t, ctx, db)

		price := map[string]any{
			"id": "price_never_seen", "object": "price", "deleted": true,
			"product": "prod_never_seen", "currency": "usd", "type": "one_time",
			"unit_amount": 499, "metadata": map[string]string{},
		}
		sendWebhook(t, testApi, "price.deleted for an unknown price is accepted", stripe.EventTypePriceDeleted, price, nil)
	})
}

func TestStripeProductsWithPrices_HidesArchivedPrices(t *testing.T) {
	database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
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
	database.WithNewTestTx(t, func(ctx context.Context, db database.Dbx) {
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
