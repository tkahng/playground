package middleware_test

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/tkahng/playground/internal/middleware"
)

// Request limits and reactions depend on the visitor's address. Anyone can send any header, so
// a header counts only if the hop that sets it is known: our proxy for X-Forwarded-For, and
// Cloudflare for CF-Connecting-IP.
func TestClientIP(t *testing.T) {
	t.Parallel()
	const (
		proxy      = "10.0.1.9:41000" // Our proxy connects from a private address.
		cloudflare = "172.70.1.2"     // In one of Cloudflare's published ranges.

		visitor = "203.0.113.7"  // The address that connected to us or to our proxy.
		claimed = "198.51.100.1" // An address that only a header mentions.
	)
	tests := []struct {
		name    string
		peer    string // The address that connected to the app.
		headers map[string]string
		want    string
	}{
		// Without our proxy, no header can be trusted.
		{
			name: "direct visitor",
			peer: visitor + ":5000",
			want: visitor,
		},
		{
			name: "direct visitor with headers",
			peer: visitor + ":5000",
			headers: map[string]string{
				"X-Forwarded-For":  cloudflare,
				"CF-Connecting-IP": claimed,
				"X-Real-IP":        claimed,
			},
			want: visitor,
		},

		// Through our proxy, X-Forwarded-For is right, but the visitor didn't come from
		// Cloudflare, so Cloudflare's header is not.
		{
			name:    "through the proxy only",
			peer:    proxy,
			headers: map[string]string{"X-Forwarded-For": visitor, "CF-Connecting-IP": claimed},
			want:    visitor,
		},
		{
			name: "other headers are ignored",
			peer: proxy,
			headers: map[string]string{
				"X-Forwarded-For": visitor,
				"X-Client-IP":     claimed,
				"True-Client-IP":  claimed,
			},
			want: visitor,
		},
		// The proxy adds its address last. Anything before that came from the visitor.
		{
			name: "only the last forwarded address counts",
			peer: proxy,
			headers: map[string]string{
				"X-Forwarded-For":  cloudflare + ", " + visitor,
				"CF-Connecting-IP": claimed,
			},
			want: visitor,
		},

		// Through Cloudflare and our proxy, as in production, Cloudflare's header is right.
		{
			name:    "through Cloudflare and the proxy",
			peer:    proxy,
			headers: map[string]string{"X-Forwarded-For": cloudflare, "CF-Connecting-IP": claimed},
			want:    claimed,
		},
		{
			name:    "through Cloudflare over IPv6",
			peer:    proxy,
			headers: map[string]string{"X-Forwarded-For": "2400:cb00::1", "CF-Connecting-IP": "2001:db8::1"},
			want:    "2001:db8::1",
		},

		// If a header is missing or can't be read, use the last address that is known.
		{
			name:    "Cloudflare without a visitor address",
			peer:    proxy,
			headers: map[string]string{"X-Forwarded-For": cloudflare},
			want:    cloudflare,
		},
		{
			name: "proxy without headers",
			peer: proxy,
			want: "10.0.1.9",
		},
		{
			name:    "unreadable forwarded address",
			peer:    proxy,
			headers: map[string]string{"X-Forwarded-For": "unknown"},
			want:    "10.0.1.9",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = tt.peer
			for name, value := range tt.headers {
				r.Header.Set(name, value)
			}

			assert.Equal(t, tt.want, middleware.ClientIP(r))
		})
	}
}
