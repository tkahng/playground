package services

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestItemQuantityParams(t *testing.T) {
	params := itemQuantityParams("price_year", 3)
	assert.Equal(t, int64(3), *params.Quantity)
	assert.Equal(t, "price_year", *params.Price)
	if assert.NotNil(t, params.ProrationBehavior, "Stripe's default waits for the next invoice") {
		assert.Equal(t, "always_invoice", *params.ProrationBehavior)
	}
}
