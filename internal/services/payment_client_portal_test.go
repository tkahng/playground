package services

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	stripe "github.com/stripe/stripe-go/v87"
)

func TestPortalSubscriptionUpdateParams(t *testing.T) {
	t.Parallel()
	t.Run("plans present: switching enabled with those plans", func(t *testing.T) {
		prods := []*stripe.BillingPortalConfigurationFeaturesSubscriptionUpdateProductParams{
			{Product: stripe.String("prod_pro"), Prices: stripe.StringSlice([]string{"price_month"})},
		}
		params := portalSubscriptionUpdateParams(prods)
		require.NotNil(t, params)
		assert.True(t, *params.Enabled)
		assert.Equal(t, prods, params.Products)
	})
	t.Run("no plans: switching disabled and no products sent", func(t *testing.T) {
		params := portalSubscriptionUpdateParams(nil)
		require.NotNil(t, params)
		assert.False(t, *params.Enabled)
		assert.Nil(t, params.Products)
		assert.Nil(t, params.DefaultAllowedUpdates)
	})
}
