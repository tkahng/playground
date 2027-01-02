package apis_test

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/testdb"
)

// Browsers let a page on another address use the API only if the response names that address. Only
// the app's own address and the extra ones from the settings get that.
func TestAllowedOrigins(t *testing.T) {
	t.Parallel()

	// An app with its own address and one extra address. These requests need no database.
	config := conf.ZeroEnvConfig()
	config.AppUrl = "https://app.example.com"
	config.AllowedOrigins = []string{"http://localhost:5173"}
	router := apis.NewAppApiWithRouter(core.NewTestBaseApp(config, &database.Queries{})).Router()

	tests := []struct {
		origin  string
		allowed bool
	}{
		{origin: "https://app.example.com", allowed: true},
		{origin: "http://localhost:5173", allowed: true},
		{origin: "https://other.example.com"},
		{origin: "http://app.example.com"},
		{origin: "https://app.example.com.other.com"},
		{origin: "null"},
	}
	for _, tt := range tests {
		t.Run(tt.origin, func(t *testing.T) {
			t.Parallel()
			want := ""
			if tt.allowed {
				want = tt.origin
			}

			// The question a browser asks before it sends a change, for each method the API uses.
			for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
				r := httptest.NewRequest(http.MethodOptions, "/api/auth/me", nil)
				r.Header.Set("Origin", tt.origin)
				r.Header.Set("Access-Control-Request-Method", method)
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				assert.Equal(t, want, w.Header().Get("Access-Control-Allow-Origin"), method)
			}

			// A normal request, whose response the page may only read if it is named.
			r := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
			r.Header.Set("Origin", tt.origin)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			assert.Equal(t, want, w.Header().Get("Access-Control-Allow-Origin"))
		})
	}
}

// Every response tells the browser not to guess file types, not to show the app inside another
// page, and not to send full addresses to other websites.
func TestSecurityHeaders(t *testing.T) {
	t.Parallel()
	api := apis.NewAppApiWithRouter(core.NewTestBaseApp(conf.ZeroEnvConfig(), &database.Queries{}))
	api.RegisterRoutes()

	// A page of the React app, a missing file, and an API route that refuses the request.
	for _, path := range []string{"/signin", "/assets/missing.js", "/api/auth/me"} {
		w := httptest.NewRecorder()
		api.Router().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))

		assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"), path)
		assert.Equal(t, "DENY", w.Header().Get("X-Frame-Options"), path)
		assert.Equal(t, "strict-origin-when-cross-origin", w.Header().Get("Referrer-Policy"), path)
	}
}

// Uploading a large file over a slow connection takes longer than other requests may take.
func TestApi_UploadMedia_MayTakeLongerThanOtherRequests(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		user := core.CreateUserWithOptions(t, testApi.App, core.UserWithVerifiedNow())
		header, _ := core.CreateAccessHeaderAndRefreshToken(t, testApi.App, user.User.Email)

		// A real server, because only that has time limits. Half a second is enough to reach the
		// route, which then sets its own limit.
		const limit = 500 * time.Millisecond
		server := httptest.NewUnstartedServer(testApi.Router)
		server.Config.ReadTimeout = limit
		server.Config.WriteTimeout = limit
		server.Start()
		defer server.Close()

		// A form without files, so that the test needs no storage.
		const body = "--form\r\nContent-Disposition: form-data; name=\"note\"\r\n\r\nhello\r\n--form--\r\n"
		conn, err := net.Dial("tcp", server.Listener.Addr().String())
		require.NoError(t, err)
		defer func() { _ = conn.Close() }()
		request := "POST /media HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n" + header +
			fmt.Sprintf("\r\nContent-Type: multipart/form-data; boundary=form\r\nContent-Length: %d\r\n\r\n", len(body))
		_, err = io.WriteString(conn, request)
		require.NoError(t, err)

		// Send the form only after the server's limit has passed.
		time.Sleep(2 * limit)
		_, err = io.WriteString(conn, body)
		require.NoError(t, err)

		// The upload is still accepted, and its answer arrives.
		answer, err := io.ReadAll(conn)
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(string(answer), "HTTP/1.1 204"), "got %q", answer)
	})
}
