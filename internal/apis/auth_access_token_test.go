package apis_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
)

// An access token signs in only through the Authorization header.
func TestAccessToken_OnlyInTheHeader(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App)
		header := core.CreateTokenHeader(t, testApi.App, user.User.Email)
		_, token, _ := strings.Cut(header, "Bearer ")

		// The token works in the header, so the next check fails only because of its place.
		assert.Equal(t, http.StatusOK, testApi.TestApi.Get("/auth/me", header).Code)
		inAddress := testApi.TestApi.Get("/auth/me?access_token=" + url.QueryEscape(token))
		assert.Equal(t, http.StatusUnauthorized, inAddress.Code)
	})
}
