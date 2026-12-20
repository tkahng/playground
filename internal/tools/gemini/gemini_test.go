package gemini

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/conf"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGenerateProjectPlan_SendsKeyInHeader(t *testing.T) {
	client := NewClient(conf.AiConfig{GoogleGeminiApiKey: "test-key"})
	var got *http.Request
	client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		got = r
		return nil, errors.New("no connection")
	})

	_, err := client.GenerateProjectPlan(t.Context(), "plan")

	require.ErrorContains(t, err, "no connection")
	assert.NotContains(t, err.Error(), "test-key")
	assert.Equal(t, "test-key", got.Header.Get("x-goog-api-key"))
	assert.Empty(t, got.URL.RawQuery)
}
