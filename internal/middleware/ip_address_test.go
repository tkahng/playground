package middleware_test

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/tkahng/playground/internal/middleware"
)

func TestClientIP(t *testing.T) {
	t.Parallel()
	const (
		proxy      = "10.0.1.9:41000"
		cloudflare = "172.70.1.2"
	)
	tests := []struct {
		name    string
		peer    string
		headers map[string]string
		want    string
	}{
		{"direct visitor", "203.0.113.7:5000", nil, "203.0.113.7"},
		{"direct visitor with headers", "203.0.113.7:5000", map[string]string{
			"X-Forwarded-For": cloudflare, "CF-Connecting-IP": "198.51.100.1", "X-Real-IP": "198.51.100.1",
		}, "203.0.113.7"},
		{"through the proxy only", proxy, map[string]string{
			"X-Forwarded-For": "203.0.113.7", "CF-Connecting-IP": "198.51.100.1",
		}, "203.0.113.7"},
		{"through Cloudflare and the proxy", proxy, map[string]string{
			"X-Forwarded-For": cloudflare, "CF-Connecting-IP": "198.51.100.1",
		}, "198.51.100.1"},
		{"through Cloudflare over IPv6", proxy, map[string]string{
			"X-Forwarded-For": "2400:cb00::1", "CF-Connecting-IP": "2001:db8::1",
		}, "2001:db8::1"},
		{"only the last forwarded address counts", proxy, map[string]string{
			"X-Forwarded-For": cloudflare + ", 203.0.113.7", "CF-Connecting-IP": "198.51.100.1",
		}, "203.0.113.7"},
		{"other headers are ignored", proxy, map[string]string{
			"X-Forwarded-For": "203.0.113.7", "X-Client-IP": "198.51.100.1", "True-Client-IP": "198.51.100.1",
		}, "203.0.113.7"},
		{"Cloudflare without a visitor address", proxy, map[string]string{
			"X-Forwarded-For": cloudflare,
		}, cloudflare},
		{"proxy without headers", proxy, nil, "10.0.1.9"},
		{"unreadable forwarded address", proxy, map[string]string{"X-Forwarded-For": "unknown"}, "10.0.1.9"},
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
