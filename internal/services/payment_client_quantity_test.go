package services

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/models"
)

func TestItemQuantityParams(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status models.StripeSubscriptionStatus
		want   *string
	}{
		{status: models.StripeSubscriptionStatusActive, want: stripe.String("always_invoice")},
		{status: models.StripeSubscriptionStatusTrialing, want: stripe.String("always_invoice")},
		{status: models.StripeSubscriptionStatusPastDue, want: stripe.String("always_invoice")},
		{status: models.StripeSubscriptionStatusUnpaid, want: stripe.String("none")},
		{status: models.StripeSubscriptionStatusPaused, want: nil},
	}
	for _, tt := range tests {
		t.Run(string(tt.status), func(t *testing.T) {
			params := itemQuantityParams(3, tt.status)
			assert.Equal(t, int64(3), *params.Quantity)
			assert.Nil(t, params.Price, "the saved price can be older than the plan in Stripe")
			assert.Equal(t, tt.want, params.ProrationBehavior)
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The seat job retries by itself. Retries inside one attempt would use up the job's time limit.
func TestStripeClient_UpdateItemQuantity_TriesOnce(t *testing.T) {
	// Not parallel: it replaces http.DefaultTransport.
	transport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = transport })
	requests := 0
	http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		requests++
		return nil, context.DeadlineExceeded
	})

	_, err := NewPaymentClient(conf.StripeConfig{ApiKey: "sk_test"}).UpdateItemQuantity(t.Context(), "si_1", 2, models.StripeSubscriptionStatusActive)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Equal(t, 1, requests)
}

func TestStripeClient_UpdateItemQuantity_StopsWithContext(t *testing.T) {
	// Not parallel: it replaces http.DefaultTransport.
	transport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = transport })
	ctx, cancel := context.WithCancel(t.Context())
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		cancel()
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-time.After(time.Second):
			return nil, errors.New("request kept running")
		}
	})

	_, err := NewPaymentClient(conf.StripeConfig{ApiKey: "sk_test"}).UpdateItemQuantity(ctx, "si_1", 2, models.StripeSubscriptionStatusActive)

	require.ErrorIs(t, err, context.Canceled)
}
