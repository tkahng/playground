package services

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stripe/stripe-go/v87"
	"github.com/tkahng/playground/internal/models"
)

func TestItemQuantityParams(t *testing.T) {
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
