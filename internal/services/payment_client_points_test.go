package services

import (
	"net/url"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPointsCheckoutParams_ReturnsToExistingPages(t *testing.T) {
	t.Parallel()
	routes, err := os.ReadFile("../../ui/src/routeTree.gen.ts")
	require.NoError(t, err)

	params := pointsCheckoutParams("https://app.example.com", "cus_1", "user_1", 500, "price_1")
	for name, address := range map[string]*string{"paid": params.SuccessURL, "went back": params.CancelURL} {
		t.Run(name, func(t *testing.T) {
			require.NotNil(t, address)
			u, err := url.Parse(*address)
			require.NoError(t, err)
			assert.Equal(t, "app.example.com", u.Host)
			assert.Contains(t, string(routes), "'"+u.Path+"': typeof")
		})
	}
}
