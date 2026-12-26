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

func TestRequestLimit(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		// Every request comes from the same proxy, as in production.
		get := func(path, visitor string) int {
			r := httptest.NewRequest(http.MethodGet, path, nil)
			r.RemoteAddr = "10.0.1.9:41000"
			r.Header.Set("X-Forwarded-For", "172.70.1.2")
			r.Header.Set("CF-Connecting-IP", visitor)
			w := httptest.NewRecorder()
			testApi.Router.ServeHTTP(w, r)
			return w.Code
		}

		for range 150 {
			assert.NotEqual(t, http.StatusTooManyRequests, get("/assets/index.js", "198.51.100.1"), "page files are not limited")
		}
		for range 100 {
			assert.NotEqual(t, http.StatusTooManyRequests, get("/api/auth/me", "198.51.100.1"))
		}
		assert.Equal(t, http.StatusTooManyRequests, get("/api/auth/me", "198.51.100.1"))
		assert.NotEqual(t, http.StatusTooManyRequests, get("/api/auth/me", "198.51.100.2"), "another visitor is not affected")
	})
}
