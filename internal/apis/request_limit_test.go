package apis_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
)

// Each visitor can send 100 API requests a minute. Page files don't count, and one visitor's
// requests don't use up another's limit, although all of them arrive through the same proxy.
//
// This sends requests through the whole app, to check that the limit is really in use.
// TestClientIP covers how the visitor's address is found.
func TestRequestLimit(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		const (
			pageFile = "/assets/index.js"
			apiRoute = "/api/auth/me"

			visitor      = "198.51.100.1"
			otherVisitor = "198.51.100.2"
		)

		// Only 429 matters here. Allowed requests get other errors, because nobody is signed
		// in and the file doesn't exist.
		isLimited := func(path, visitor string) bool {
			return getAsVisitor(testApi, path, visitor) == http.StatusTooManyRequests
		}

		// More page files than the limit allows are all served.
		for range 150 {
			assert.False(t, isLimited(pageFile, visitor), "page files are not limited")
		}

		// The visitor still has all 100 API requests, so the files didn't count.
		for range 100 {
			assert.False(t, isLimited(apiRoute, visitor), "the first 100 API requests are allowed")
		}
		assert.True(t, isLimited(apiRoute, visitor), "request 101 is refused")

		// Someone else can still use the API.
		assert.False(t, isLimited(apiRoute, otherVisitor), "another visitor has a separate limit")
	})
}

// getAsVisitor sends a GET request with sendAsVisitor.
func getAsVisitor(testApi *apis.TestApi, path, visitor string) int {
	return sendAsVisitor(testApi, httptest.NewRequest(http.MethodGet, path, nil), visitor)
}

// sendAsVisitor sends a request the way it arrives in production, and returns the status. The
// connection comes from our proxy, X-Forwarded-For holds a Cloudflare address, and only
// CF-Connecting-IP says who the visitor is.
func sendAsVisitor(testApi *apis.TestApi, r *http.Request, visitor string) int {
	r.RemoteAddr = "10.0.1.9:41000"
	r.Header.Set("X-Forwarded-For", "172.70.1.2")
	r.Header.Set("CF-Connecting-IP", visitor)

	w := httptest.NewRecorder()
	testApi.Router.ServeHTTP(w, r)
	return w.Code
}
