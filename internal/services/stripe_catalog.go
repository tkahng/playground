package services

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/tkahng/playground/internal/apierrors"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/tools/types"
)

// This file holds the rule for what can be sold: the product's "type" metadata
// says what it is, and its prices must fit that type. A "type" on a price is
// ignored. Checkout and the admin warnings both use it.

func productType(product *models.StripeProduct) (models.StripeProductType, error) {
	switch t := models.StripeProductType(product.Metadata[models.StripeProductTypeMetadataKey]); t {
	case models.StripeProductTypeSubscription, models.StripeProductTypePoints:
		return t, nil
	case "":
		return "", errors.New(`the product has no type: set "type" to "subscription" or "points" in its Stripe metadata`)
	default:
		return "", fmt.Errorf(`the product type %q is not valid: set "type" to "subscription" or "points" in its Stripe metadata`, string(t))
	}
}

func checkPriceFitsType(price *models.StripePrice, productType models.StripeProductType) error {
	switch productType {
	case models.StripeProductTypeSubscription:
		if price.Type != models.StripePricingTypeRecurring {
			return fmt.Errorf("price %s is one-time, but a subscription product needs recurring prices", price.ID)
		}
	case models.StripeProductTypePoints:
		if price.Type != models.StripePricingTypeOneTime {
			return fmt.Errorf("price %s is recurring, but a points product needs one-time prices", price.ID)
		}
		if _, err := pricePointsAmount(price); err != nil {
			return err
		}
	}
	return nil
}

func pricePointsAmount(price *models.StripePrice) (int64, error) {
	value := price.Metadata["points_amount"]
	if value == "" {
		return 0, fmt.Errorf(`price %s has no "points_amount" in its Stripe metadata`, price.ID)
	}
	amount, err := strconv.ParseInt(value, 10, 64)
	if err != nil || amount <= 0 {
		return 0, fmt.Errorf(`price %s has an invalid "points_amount" %q: it must be a whole number above 0`, price.ID, value)
	}
	return amount, nil
}

// findSellablePrice returns the price if it and its product are active, the
// product has the wanted type and the price fits it.
func (srv *StripeService) findSellablePrice(ctx context.Context, priceID string, want models.StripeProductType) (*models.StripePrice, error) {
	active := types.OptionalParam[bool]{IsSet: true, Value: true}
	price, err := srv.adapter.Price().FindPrice(ctx, &stores.StripePriceFilter{Ids: []string{priceID}, Active: active})
	if err != nil {
		return nil, err
	}
	if price == nil {
		return nil, apierrors.BadRequest("price not found or inactive")
	}
	product, err := srv.adapter.Product().FindProduct(ctx, &stores.StripeProductFilter{Ids: []string{price.ProductID}, Active: active})
	if err != nil {
		return nil, err
	}
	if product == nil {
		return nil, apierrors.BadRequest("product not found or inactive")
	}
	got, err := productType(product)
	if err != nil {
		return nil, apierrors.BadRequest(err.Error())
	}
	if got != want {
		return nil, apierrors.BadRequest(fmt.Sprintf("price is not a %s price", want))
	}
	if err := checkPriceFitsType(price, got); err != nil {
		return nil, apierrors.BadRequest(err.Error())
	}
	return price, nil
}

// ProductWarnings implements PaymentService.
func (srv *StripeService) ProductWarnings(product *models.StripeProduct) []string {
	if product == nil || !product.Active {
		return nil
	}
	t, err := productType(product)
	if err != nil {
		return []string{err.Error()}
	}
	var warnings []string
	for _, price := range product.Prices {
		if !price.Active {
			continue
		}
		if err := checkPriceFitsType(price, t); err != nil {
			warnings = append(warnings, err.Error())
		}
	}
	return warnings
}
