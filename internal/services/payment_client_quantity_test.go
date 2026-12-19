package services

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestItemQuantityParams(t *testing.T) {
	params := itemQuantityParams(3)
	assert.Equal(t, int64(3), *params.Quantity)
	assert.Nil(t, params.Price, "the saved price can be older than the plan in Stripe")
	if assert.NotNil(t, params.ProrationBehavior, "Stripe's default waits for the next invoice") {
		assert.Equal(t, "always_invoice", *params.ProrationBehavior)
	}
}
