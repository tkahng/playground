package middleware

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/httprate"
)

// KeyByClientIP makes a request limit count each visitor's address.
func KeyByClientIP(r *http.Request) (string, error) {
	return httprate.CanonicalizeIP(ClientIP(r)), nil
}

// LimitApiRequests limits how many API requests each visitor can send. One page can load
// dozens of files, so those don't count.
func LimitApiRequests(limit int, window time.Duration) HTTPMiddlewareFunc {
	limiter := httprate.LimitBy(limit, window, KeyByClientIP)
	return func(next http.Handler) http.Handler {
		limited := limiter(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				limited.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
