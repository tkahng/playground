package gemini

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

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

// When Gemini doesn't answer, we give up after a minute. The person then sees an error while the
// server can still send one, and no project is created later.
func TestGenerateProjectPlan_StopsWaiting(t *testing.T) {
	// Time in here is simulated, so the minute passes at once.
	synctest.Test(t, func(t *testing.T) {
		client := NewClient(conf.AiConfig{GoogleGeminiApiKey: "test-key"})
		// A server that never answers. Five minutes stand for "never", so that the test also ends
		// without a limit.
		client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			select {
			case <-r.Context().Done():
				return nil, r.Context().Err()
			case <-time.After(5 * time.Minute):
				return nil, errors.New("still no answer")
			}
		})
		start := time.Now()

		_, err := client.GenerateProjectPlan(t.Context(), "plan")

		// The text of this error varies, so check its kind.
		require.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Equal(t, time.Minute, time.Since(start))
	})
}
