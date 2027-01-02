package services

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/models"
)

// stubStripe answers every request to Stripe with handle, which gets the path and the sent
// values. Tests that use it can't run in parallel, because it replaces http.DefaultTransport.
func stubStripe(t *testing.T, handle func(path string, values url.Values) (int, string)) *StripeClient {
	t.Helper()
	transport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = transport })
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		values := r.URL.Query()
		if r.Body != nil {
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			sent, err := url.ParseQuery(string(body))
			require.NoError(t, err)
			for key, value := range sent {
				values[key] = value
			}
		}
		status, body := handle(r.Method+" "+r.URL.Path, values)
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	return NewPaymentClient(conf.StripeConfig{ApiKey: "sk_test"})
}

// Every open checkout has to be closed, also when they don't fit on one page of Stripe's list.
func TestStripeClient_ExpireOpenCheckoutSessions(t *testing.T) {
	// Two pages with one checkout each.
	var closed []string
	client := stubStripe(t, func(path string, values url.Values) (int, string) {
		if id, ok := strings.CutSuffix(strings.TrimPrefix(path, "POST /v1/checkout/sessions/"), "/expire"); ok {
			closed = append(closed, id)
			return http.StatusOK, `{}`
		}
		assert.Equal(t, "GET /v1/checkout/sessions", path)
		assert.Equal(t, "cus_1", values.Get("customer"))
		assert.Equal(t, "open", values.Get("status"))
		if values.Get("starting_after") == "" {
			return http.StatusOK, `{"has_more": true, "data": [{"id": "cs_1"}]}`
		}
		return http.StatusOK, `{"has_more": false, "data": [{"id": "cs_2"}]}`
	})

	require.NoError(t, client.ExpireOpenCheckoutSessions(t.Context(), "cus_1"))
	assert.Equal(t, []string{"cs_1", "cs_2"}, closed)
}

// A checkout that was paid in the meantime can't be closed. The caller has to know, because
// the customer may have a plan now.
func TestStripeClient_ExpireOpenCheckoutSessions_ReportsFailure(t *testing.T) {
	client := stubStripe(t, func(path string, _ url.Values) (int, string) {
		if strings.HasPrefix(path, "POST") {
			return http.StatusBadRequest, `{"error": {"type": "invalid_request_error", "message": "not open"}}`
		}
		return http.StatusOK, `{"data": [{"id": "cs_1"}]}`
	})

	assert.ErrorContains(t, client.ExpireOpenCheckoutSessions(t.Context(), "cus_1"), "close checkout cs_1")
}

// A customer that Stripe doesn't have can't be billed, so it must not block a deletion. Any
// other error must.
func TestStripeClient_ListsOfUnknownCustomer(t *testing.T) {
	param := "customer"
	client := stubStripe(t, func(string, url.Values) (int, string) {
		return http.StatusBadRequest, fmt.Sprintf(`{"error": {"code": "resource_missing", "param": %q}}`, param)
	})

	// Stripe answers this for a customer that doesn't exist or was deleted there.
	assert.NoError(t, client.ExpireOpenCheckoutSessions(t.Context(), "cus_1"))
	subscriptions, err := client.ListSubscriptions(t.Context(), "cus_1")
	assert.NoError(t, err)
	assert.Empty(t, subscriptions)

	// Something else is missing.
	param = "starting_after"
	assert.Error(t, client.ExpireOpenCheckoutSessions(t.Context(), "cus_1"))
	_, err = client.ListSubscriptions(t.Context(), "cus_1")
	assert.Error(t, err)
}

// Stripe leaves canceled subscriptions out unless it is asked for all of them.
func TestStripeClient_ListSubscriptions(t *testing.T) {
	client := stubStripe(t, func(path string, values url.Values) (int, string) {
		assert.Equal(t, "GET /v1/subscriptions", path)
		assert.Equal(t, "cus_1", values.Get("customer"))
		assert.Equal(t, "all", values.Get("status"))
		return http.StatusOK, `{"data": [{"id": "sub_1", "status": "canceled"}, {"id": "sub_2", "status": "active"}]}`
	})

	subscriptions, err := client.ListSubscriptions(t.Context(), "cus_1")

	require.NoError(t, err)
	require.Len(t, subscriptions, 2)
	assert.Equal(t, stripe.SubscriptionStatusActive, subscriptions[1].Status)
}

// The metadata is how Stripe's history is matched to our teams and users after they are gone,
// so it has to be on the subscription and the payment, not only on the checkout.
func TestStripeClient_CheckoutMetadata(t *testing.T) {
	var sent url.Values
	client := stubStripe(t, func(_ string, values url.Values) (int, string) {
		sent = values
		return http.StatusOK, `{}`
	})

	// A plan names its team.
	team := &models.Team{ID: uuid.New()}
	_, err := client.CreateCheckoutSession(t.Context(), "cus_1", team, "price_1", 2, nil)
	require.NoError(t, err)
	assert.Equal(t, team.ID.String(), sent.Get("subscription_data[metadata][team_id]"))

	// A points payment says who bought how many. The webhook reads the same from the checkout.
	_, err = client.CreatePointsCheckoutSession(t.Context(), "cus_2", "user-1", 500, "price_2")
	require.NoError(t, err)
	for _, prefix := range []string{"metadata", "payment_intent_data[metadata]"} {
		assert.Equal(t, "points", sent.Get(prefix+"[purchase_type]"))
		assert.Equal(t, "user-1", sent.Get(prefix+"[user_id]"))
		assert.Equal(t, "500", sent.Get(prefix+"[points_amount]"))
	}
}

// Someone who goes back from Stripe's page has to land in the app, on the page where they can
// choose a plan again. Without an address, Stripe shows no way back.
func TestStripeClient_CreateCheckoutSession_ReturnsToBillingPage(t *testing.T) {
	var sent url.Values
	client := stubStripe(t, func(_ string, values url.Values) (int, string) {
		sent = values
		return http.StatusOK, `{}`
	})
	client.config.StripeAppUrl = "https://app.example"

	_, err := client.CreateCheckoutSession(t.Context(), "cus_1", &models.Team{ID: uuid.New(), Slug: "my-team"}, "price_1", 1, nil)

	require.NoError(t, err)
	assert.Equal(t, "https://app.example/teams/my-team/settings/billing", sent.Get("cancel_url"))
}
