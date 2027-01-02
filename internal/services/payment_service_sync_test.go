package services_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	stripe "github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/types"
)

func TestStripeService_UpsertPriceProductFromStripe(t *testing.T) {
	t.Parallel()
	t.Run("syncs products and prices from stripe client", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			adpt := stores.NewDbAdapterDecorators(db)
			client := services.NewMockPaymentClient()
			svc := services.NewPaymentService(client, adpt, services.NewDbLedgerService(adpt))

			err := svc.UpsertPriceProductFromStripe(ctx)
			require.NoError(t, err)

			products, err := adpt.Product().ListProducts(ctx, &stores.StripeProductFilter{
				PaginatedInput: stores.PaginatedInput{PerPage: 100},
			})
			require.NoError(t, err)
			assert.Len(t, products, len(services.Products), "all mock products should be upserted")

			prices, err := adpt.Price().ListPrices(ctx, &stores.StripePriceFilter{
				PaginatedInput: stores.PaginatedInput{PerPage: 100},
			})
			require.NoError(t, err)
			assert.Len(t, prices, len(services.Prices), "all mock prices should be upserted")
		})
	})

	t.Run("is idempotent - second sync overwrites without error", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			adpt := stores.NewDbAdapterDecorators(db)
			client := services.NewMockPaymentClient()
			svc := services.NewPaymentService(client, adpt, services.NewDbLedgerService(adpt))

			require.NoError(t, svc.UpsertPriceProductFromStripe(ctx))
			require.NoError(t, svc.UpsertPriceProductFromStripe(ctx))

			products, err := adpt.Product().ListProducts(ctx, &stores.StripeProductFilter{
				PaginatedInput: stores.PaginatedInput{PerPage: 100},
			})
			require.NoError(t, err)
			assert.Len(t, products, len(services.Products))
		})
	})

	t.Run("deactivates products and prices deleted in stripe", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			adpt := stores.NewDbAdapterDecorators(db)
			client := services.NewMockPaymentClient()
			svc := services.NewPaymentService(client, adpt, services.NewDbLedgerService(adpt))

			// First sync: Stripe also has the points product and price.
			client.FindAllProductsFunc = func() ([]*stripe.Product, error) {
				return append([]*stripe.Product{services.PointsProduct}, services.Products...), nil
			}
			client.FindAllPricesFunc = func() ([]*stripe.Price, error) {
				return append([]*stripe.Price{services.PointsPrice100}, services.Prices...), nil
			}
			require.NoError(t, svc.UpsertPriceProductFromStripe(ctx))

			// Second sync: the points product and price were deleted in Stripe.
			client.FindAllProductsFunc = func() ([]*stripe.Product, error) { return services.Products, nil }
			client.FindAllPricesFunc = func() ([]*stripe.Price, error) { return services.Prices, nil }
			require.NoError(t, svc.UpsertPriceProductFromStripe(ctx))

			product, err := adpt.Product().FindProductById(ctx, services.PointsProduct.ID)
			require.NoError(t, err)
			require.NotNil(t, product)
			assert.False(t, product.Active, "product missing from stripe should be inactive")

			price, err := adpt.Price().FindPrice(ctx, &stores.StripePriceFilter{Ids: []string{services.PointsPrice100.ID}})
			require.NoError(t, err)
			require.NotNil(t, price)
			assert.False(t, price.Active, "price missing from stripe should be inactive")

			active, err := adpt.Product().ListProducts(ctx, &stores.StripeProductFilter{
				PaginatedInput: stores.PaginatedInput{PerPage: 100},
				Active:         types.OptionalParam[bool]{IsSet: true, Value: true},
			})
			require.NoError(t, err)
			assert.Len(t, active, len(services.Products), "products still in stripe stay active")
		})
	})

	t.Run("deactivates stale rows across multiple pages", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			adpt := stores.NewDbAdapterDecorators(db)
			client := services.NewMockPaymentClient()
			svc := services.NewPaymentService(client, adpt, services.NewDbLedgerService(adpt))

			// More stale rows than fit in one page (page size is 100), so a
			// paging bug (unstable order, or updating while paging) would
			// leave some of them active.
			const staleProducts, stalePrices = 250, 150
			for i := range staleProducts {
				require.NoError(t, adpt.Product().UpsertProduct(ctx, &models.StripeProduct{
					ID: fmt.Sprintf("prod_stale_%03d", i), Active: true, Name: "stale", Metadata: map[string]string{},
				}))
			}
			for i := range stalePrices {
				require.NoError(t, adpt.Price().UpsertPrice(ctx, &models.StripePrice{
					ID: fmt.Sprintf("price_stale_%03d", i), ProductID: "prod_stale_000", Active: true,
					Currency: "usd", Type: models.StripePricingTypeOneTime, Metadata: map[string]string{},
				}))
			}

			require.NoError(t, svc.UpsertPriceProductFromStripe(ctx))

			activeProducts, err := adpt.Product().CountProducts(ctx, &stores.StripeProductFilter{
				Active: types.OptionalParam[bool]{IsSet: true, Value: true},
			})
			require.NoError(t, err)
			assert.Equal(t, int64(len(services.Products)), activeProducts, "only products still in stripe stay active")

			activePrices, err := adpt.Price().CountPrices(ctx, &stores.StripePriceFilter{
				Active: types.OptionalParam[bool]{IsSet: true, Value: true},
			})
			require.NoError(t, err)
			var wantPrices int64
			for _, p := range services.Prices {
				if p.Active {
					wantPrices++
				}
			}
			assert.Equal(t, wantPrices, activePrices, "only prices still in stripe stay active")
		})
	})

	t.Run("keeps catalog active when stripe returns no products", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			adpt := stores.NewDbAdapterDecorators(db)
			client := services.NewMockPaymentClient()
			svc := services.NewPaymentService(client, adpt, services.NewDbLedgerService(adpt))
			require.NoError(t, svc.UpsertPriceProductFromStripe(ctx))
			wantProducts, wantPrices := countActive(t, ctx, adpt)

			client.FindAllProductsFunc = func() ([]*stripe.Product, error) { return nil, nil }
			client.FindAllPricesFunc = func() ([]*stripe.Price, error) { return nil, nil }
			require.ErrorContains(t, svc.UpsertPriceProductFromStripe(ctx), "stripe returned no products")

			gotProducts, gotPrices := countActive(t, ctx, adpt)
			assert.Equal(t, wantProducts, gotProducts)
			assert.Equal(t, wantPrices, gotPrices)
		})
	})

	t.Run("keeps prices active when stripe returns no prices", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			adpt := stores.NewDbAdapterDecorators(db)
			client := services.NewMockPaymentClient()
			svc := services.NewPaymentService(client, adpt, services.NewDbLedgerService(adpt))
			require.NoError(t, svc.UpsertPriceProductFromStripe(ctx))
			_, wantPrices := countActive(t, ctx, adpt)

			client.FindAllPricesFunc = func() ([]*stripe.Price, error) { return nil, nil }
			require.ErrorContains(t, svc.UpsertPriceProductFromStripe(ctx), "stripe returned no prices")

			_, gotPrices := countActive(t, ctx, adpt)
			assert.Equal(t, wantPrices, gotPrices)
		})
	})

	t.Run("succeeds when stripe and the local catalog are both empty", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			client := services.NewMockPaymentClient()
			adpt := stores.NewDbAdapterDecorators(db)
			svc := services.NewPaymentService(client, adpt, services.NewDbLedgerService(adpt))
			client.FindAllProductsFunc = func() ([]*stripe.Product, error) { return nil, nil }
			client.FindAllPricesFunc = func() ([]*stripe.Price, error) { return nil, nil }
			require.NoError(t, svc.UpsertPriceProductFromStripe(ctx))
		})
	})

	t.Run("keeps products and prices created during the sync active", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			adpt := stores.NewDbAdapterDecorators(db)
			client := services.NewMockPaymentClient()
			svc := services.NewPaymentService(client, adpt, services.NewDbLedgerService(adpt))

			// The created webhooks land after Stripe built the list, so the
			// new rows exist locally but are missing from the response.
			client.FindProductByStripeIdFunc = func(string) (*stripe.Product, error) { return services.PointsProduct, nil }
			client.FindPriceByStripeIdFunc = func(string) (*stripe.Price, error) { return services.PointsPrice100, nil }
			client.FindAllProductsFunc = func() ([]*stripe.Product, error) {
				require.NoError(t, svc.UpsertProductById(ctx, services.PointsProduct.ID))
				return services.Products, nil
			}
			client.FindAllPricesFunc = func() ([]*stripe.Price, error) {
				require.NoError(t, svc.UpsertPriceById(ctx, services.PointsPrice100.ID))
				return services.Prices, nil
			}
			require.NoError(t, svc.UpsertPriceProductFromStripe(ctx))

			product, err := adpt.Product().FindProductById(ctx, services.PointsProduct.ID)
			require.NoError(t, err)
			require.NotNil(t, product)
			assert.True(t, product.Active, "product created mid-sync should stay active")

			price, err := adpt.Price().FindPrice(ctx, &stores.StripePriceFilter{Ids: []string{services.PointsPrice100.ID}})
			require.NoError(t, err)
			require.NotNil(t, price)
			assert.True(t, price.Active, "price created mid-sync should stay active")
		})
	})

	t.Run("returns error when FindAllProducts fails", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			client := services.NewMockPaymentClient()
			adpt := stores.NewDbAdapterDecorators(db)
			svc := services.NewPaymentService(client, adpt, services.NewDbLedgerService(adpt))
			client.FindAllProductsFunc = func() ([]*stripe.Product, error) {
				return nil, errors.New("stripe unavailable")
			}
			assert.ErrorContains(t, svc.UpsertPriceProductFromStripe(ctx), "stripe unavailable")
		})
	})

	t.Run("returns error when FindAllPrices fails", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			client := services.NewMockPaymentClient()
			adpt := stores.NewDbAdapterDecorators(db)
			svc := services.NewPaymentService(client, adpt, services.NewDbLedgerService(adpt))
			client.FindAllPricesFunc = func() ([]*stripe.Price, error) {
				return nil, errors.New("stripe prices unavailable")
			}
			assert.ErrorContains(t, svc.UpsertPriceProductFromStripe(ctx), "stripe prices unavailable")
		})
	})
}

// A product that can't be saved must be reported, but must not keep the rest of the catalog from
// being synced, and must not be taken for one that was deleted in Stripe.
func TestStripeService_UpsertPriceProductFromStripe_ReportsFailedProduct(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adpt := stores.NewDbAdapterDecorators(db)
		client := services.NewMockPaymentClient()
		svc := services.NewPaymentService(client, adpt, services.NewDbLedgerService(adpt))

		// The whole catalog is saved, along with two products that Stripe no longer has.
		require.NoError(t, svc.UpsertPriceProductFromStripe(ctx))
		for _, id := range []string{"prod_gone_1", "prod_gone_2"} {
			require.NoError(t, adpt.Product().UpsertProduct(ctx, &models.StripeProduct{ID: id, Active: true, Name: "gone", Metadata: map[string]string{}}))
		}

		// Everything was renamed in Stripe, and one price was archived.
		renamedPro, renamedAdvanced := *services.ProProduct, *services.AdvancedProduct
		renamedPro.Name, renamedAdvanced.Name = "New Pro", "New Advanced"
		client.FindAllProductsFunc = func() ([]*stripe.Product, error) {
			return []*stripe.Product{&renamedPro, &renamedAdvanced}, nil
		}
		archived := *services.ProMonthlyPrice
		archived.Active = false
		client.FindAllPricesFunc = func() ([]*stripe.Price, error) {
			return append([]*stripe.Price{&archived}, services.Prices[1:]...), nil
		}

		// The first product to update and the first one to deactivate can't be saved. Turning off
		// the first one would work, so that it stays active only if the sync doesn't try.
		adpt.ProductFunc.UpsertProductFunc = func(ctx context.Context, product *models.StripeProduct) error {
			if product.ID == renamedPro.ID && product.Active || product.ID == "prod_gone_1" {
				return errors.New("not saved")
			}
			return adpt.ProductFunc.Delegate.UpsertProduct(ctx, product)
		}
		err := svc.UpsertPriceProductFromStripe(ctx)

		// The error names both products.
		require.Error(t, err)
		assert.ErrorContains(t, err, "save product prod_pro: not saved")
		assert.ErrorContains(t, err, "deactivate product prod_gone_1: not saved")

		// The failed product keeps its old name and stays active.
		failed, err := adpt.Product().FindProductById(ctx, renamedPro.ID)
		require.NoError(t, err)
		assert.Equal(t, services.ProProduct.Name, failed.Name)
		assert.True(t, failed.Active)

		// The products after the failed ones are synced, and so are the prices.
		synced, err := adpt.Product().FindProductById(ctx, renamedAdvanced.ID)
		require.NoError(t, err)
		assert.Equal(t, "New Advanced", synced.Name)
		gone, err := adpt.Product().FindProductById(ctx, "prod_gone_2")
		require.NoError(t, err)
		assert.False(t, gone.Active)
		price, err := adpt.Price().FindPrice(ctx, &stores.StripePriceFilter{Ids: []string{archived.ID}})
		require.NoError(t, err)
		assert.False(t, price.Active)
	})
}

// The same for prices. A price that is wrongly taken for a deleted one could no longer be bought.
func TestStripeService_UpsertPriceProductFromStripe_ReportsFailedPrice(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adpt := stores.NewDbAdapterDecorators(db)
		client := services.NewMockPaymentClient()
		svc := services.NewPaymentService(client, adpt, services.NewDbLedgerService(adpt))

		// The whole catalog is saved, along with two prices that Stripe no longer has.
		require.NoError(t, svc.UpsertPriceProductFromStripe(ctx))
		for _, id := range []string{"price_gone_1", "price_gone_2"} {
			require.NoError(t, adpt.Price().UpsertPrice(ctx, &models.StripePrice{
				ID: id, ProductID: services.ProProduct.ID, Active: true,
				Currency: "usd", Type: models.StripePricingTypeOneTime, Metadata: map[string]string{},
			}))
		}
		before, beforePrices := countActive(t, ctx, adpt)

		// The first price to update and the first one to deactivate can't be saved. Turning off
		// the first one would work, so that it stays active only if the sync doesn't try.
		adpt.PriceFunc.UpsertPriceFunc = func(ctx context.Context, price *models.StripePrice) error {
			if price.ID == services.Prices[0].ID && price.Active || price.ID == "price_gone_1" {
				return errors.New("not saved")
			}
			return adpt.PriceFunc.Delegate.UpsertPrice(ctx, price)
		}
		err := svc.UpsertPriceProductFromStripe(ctx)

		// The error names both prices.
		require.Error(t, err)
		assert.ErrorContains(t, err, "save price "+services.Prices[0].ID+": not saved")
		assert.ErrorContains(t, err, "deactivate price price_gone_1: not saved")

		// Only the second deleted price was deactivated.
		gone, err := adpt.Price().FindPrice(ctx, &stores.StripePriceFilter{Ids: []string{"price_gone_2"}})
		require.NoError(t, err)
		assert.False(t, gone.Active)
		after, afterPrices := countActive(t, ctx, adpt)
		assert.Equal(t, before, after)
		assert.Equal(t, beforePrices-1, afterPrices)
	})
}

func countActive(t *testing.T, ctx context.Context, adpt stores.StorageAdapterInterface) (products, prices int64) {
	t.Helper()
	active := types.OptionalParam[bool]{IsSet: true, Value: true}
	products, err := adpt.Product().CountProducts(ctx, &stores.StripeProductFilter{Active: active})
	require.NoError(t, err)
	prices, err = adpt.Price().CountPrices(ctx, &stores.StripePriceFilter{Active: active})
	require.NoError(t, err)
	return products, prices
}
