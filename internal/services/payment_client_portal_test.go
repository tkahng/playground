package services

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	stripe "github.com/stripe/stripe-go/v87"
)

func TestPortalSubscriptionUpdateParams(t *testing.T) {
	t.Parallel()
	t.Run("plans present: switching enabled with those plans", func(t *testing.T) {
		prods := []*stripe.BillingPortalConfigurationCreateFeaturesSubscriptionUpdateProductParams{
			{Product: stripe.String("prod_pro"), Prices: stripe.StringSlice([]string{"price_month"})},
		}
		params := portalSubscriptionUpdateParams(prods)
		require.NotNil(t, params)
		assert.True(t, *params.Enabled)
		assert.Equal(t, prods, params.Products)
		// An upgrade is paid at once, not with the next invoice.
		assert.Equal(t, "always_invoice", *params.ProrationBehavior)
	})
	t.Run("no plans: switching disabled and no products sent", func(t *testing.T) {
		params := portalSubscriptionUpdateParams(nil)
		require.NotNil(t, params)
		assert.False(t, *params.Enabled)
		assert.Nil(t, params.Products)
		assert.Nil(t, params.DefaultAllowedUpdates)
	})
}

// Stripe keeps every portal configuration, so opening the portal again must reuse the one that
// is there. A change to the plans must still reach the portal.
func TestStripeClient_CreatePortalConfiguration_ReusesSameSettings(t *testing.T) {
	// Stripe starts with a configuration from before we labelled them. It lists the newest
	// first, one per page, so finding one can take more than one request.
	type configuration struct {
		ID       string            `json:"id"`
		Metadata map[string]string `json:"metadata"`
	}
	saved := []configuration{{ID: "bpc_old"}}
	client := stubStripe(t, func(path string, values url.Values) (int, string) {
		if path == "POST /v1/billing_portal/configurations" {
			created := configuration{
				ID:       fmt.Sprintf("bpc_%d", len(saved)),
				Metadata: map[string]string{"settings_hash": values.Get("metadata[settings_hash]")},
			}
			saved = append([]configuration{created}, saved...)
			return http.StatusOK, fmt.Sprintf(`{"id": %q}`, created.ID)
		}
		assert.Equal(t, "GET /v1/billing_portal/configurations", path)
		assert.Equal(t, "true", values.Get("active"), "a session can't use an inactive configuration")
		next := 0
		for i, c := range saved {
			if c.ID == values.Get("starting_after") {
				next = i + 1
			}
		}
		page, err := json.Marshal(map[string]any{"data": saved[next : next+1], "has_more": next+1 < len(saved)})
		assert.NoError(t, err)
		return http.StatusOK, string(page)
	})
	open := func(prices ...string) string {
		t.Helper()
		id, err := client.CreatePortalConfiguration(t.Context(), &stripe.BillingPortalConfigurationCreateFeaturesSubscriptionUpdateProductParams{
			Product: stripe.String("prod_pro"), Prices: stripe.StringSlice(prices),
		})
		require.NoError(t, err)
		return id
	}

	// The first visit makes one. The second uses it again.
	assert.Equal(t, "bpc_1", open("price_month"))
	assert.Equal(t, "bpc_1", open("price_month"))

	// A new price needs another configuration, which is then reused too.
	assert.Equal(t, "bpc_2", open("price_month", "price_year"))
	assert.Equal(t, "bpc_2", open("price_month", "price_year"))

	// Going back to the earlier prices finds the earlier one, on the second page.
	assert.Equal(t, "bpc_1", open("price_month"))
	assert.Len(t, saved, 3)
}
