package apis_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apierrors"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/middleware"
	"github.com/tkahng/playground/internal/middleware/humamiddleware"
	"github.com/tkahng/playground/internal/tools/logger"
)

type errorRoute struct {
	path  string
	err   error
	panic bool
}

// newErrorRouter builds a router like the app's, with one GET route per error, and
// returns it with the buffer its request log writes to.
func newErrorRouter(t *testing.T, routes ...errorRoute) (http.Handler, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	r := chi.NewRouter()
	r.Use(middleware.InitContextAttrsMiddleware)
	r.Use(chimiddleware.RequestID)
	r.Use(middleware.SetRequestIDAttrsMiddleware)
	r.Use(apis.RequestLogger(slog.New(logger.ContextHandler{Handler: slog.NewTextHandler(&logs, nil)})))
	config := huma.DefaultConfig("test", "1.0.0")
	config.Transformers = append(config.Transformers, apis.LogReturnedError)
	api := humachi.New(r, config)
	api.UseMiddleware(humamiddleware.HumaChiMiddlewares(middleware.RecovererMiddleware())...)
	for _, route := range routes {
		huma.Get(api, route.path, func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if route.panic {
				panic("boom")
			}
			return nil, route.err
		})
	}
	huma.Post(api, "/body", func(ctx context.Context, _ *struct {
		Body struct {
			Name string `json:"name" minLength:"3"`
		}
	}) (*struct{}, error) {
		return nil, nil
	})
	return r, &logs
}

func serve(t *testing.T, h http.Handler, method, path, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var model map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &model), w.Body.String())
	return w, model
}

func TestPublicError(t *testing.T) {
	defaultLog := captureLogs(t)
	h, logs := newErrorRouter(t,
		errorRoute{path: "/plain", err: fmt.Errorf("load: %w", errors.New("secret text"))},
		errorRoute{path: "/bad-gateway", err: huma.Error502BadGateway("could not generate the project, please try again", errors.New("secret text"))},
		errorRoute{path: "/gone", err: fmt.Errorf("a: %w", fmt.Errorf("b: %w", apierrors.Gone("invitation is expired")))},
		errorRoute{path: "/conflict", err: fmt.Errorf("create team: %w", &pgconn.PgError{Code: "23505", ConstraintName: "teams_slug_key"})},
		errorRoute{path: "/lock", err: fmt.Errorf("lock customer: %w", &pgconn.PgError{Code: "55P03"})},
		errorRoute{path: "/bad-db", err: huma.Error400BadRequest("bad", &pgconn.PgError{Message: "secret_table"})},
	)

	t.Run("plain error", func(t *testing.T) {
		w, body := serve(t, h, http.MethodGet, "/plain", "")
		assert.Equal(t, http.StatusInternalServerError, w.Code)
		assert.True(t, strings.HasPrefix(body["detail"].(string), "Something went wrong. Request ID: "), body["detail"])
		assert.NotContains(t, body, "errors")
		assert.NotContains(t, w.Body.String(), "secret text")
		assert.Contains(t, logs.String(), "load: secret text", "the log must keep the cause")
	})
	t.Run("server error with a message", func(t *testing.T) {
		w, body := serve(t, h, http.MethodGet, "/bad-gateway", "")
		assert.Equal(t, http.StatusBadGateway, w.Code)
		assert.Equal(t, "could not generate the project, please try again", body["detail"])
		assert.NotContains(t, body, "errors")
		assert.NotContains(t, w.Body.String(), "secret text")
	})
	t.Run("wrapped app error", func(t *testing.T) {
		w, body := serve(t, h, http.MethodGet, "/gone", "")
		assert.Equal(t, http.StatusGone, w.Code)
		assert.Equal(t, "invitation is expired", body["detail"])
	})
	t.Run("unique violation", func(t *testing.T) {
		w, body := serve(t, h, http.MethodGet, "/conflict", "")
		assert.Equal(t, http.StatusConflict, w.Code)
		assert.Equal(t, "already exists", body["detail"])
		assert.NotContains(t, w.Body.String(), "teams_slug_key")
	})
	t.Run("lock timeout", func(t *testing.T) {
		w, body := serve(t, h, http.MethodGet, "/lock", "")
		assert.Equal(t, http.StatusServiceUnavailable, w.Code)
		assert.Equal(t, "busy, try again", body["detail"])
	})
	t.Run("invalid body", func(t *testing.T) {
		w, body := serve(t, h, http.MethodPost, "/body", `{"name":"a"}`)
		assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
		require.Contains(t, body, "errors")
		assert.Contains(t, w.Body.String(), "body.name")
	})
	t.Run("database error in a client error", func(t *testing.T) {
		w, body := serve(t, h, http.MethodGet, "/bad-db", "")
		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Equal(t, "bad", body["detail"])
		assert.NotContains(t, w.Body.String(), "secret_table")
	})
	assert.NotContains(t, logs.String(), "internal error hidden from response")
	assert.NotContains(t, defaultLog.String(), "status=500", "errors with a request go on the request's line only")
}

// Handlers that build the response themselves must not expose the error either.
func TestHumaError_HidesServerErrors(t *testing.T) {
	logs := captureLogs(t)
	err := huma.Error500InternalServerError("error listing tasks", errors.New("secret text"))
	body, marshalErr := json.Marshal(err)
	require.NoError(t, marshalErr)
	assert.Contains(t, string(body), "error listing tasks")
	assert.NotContains(t, string(body), "errors")
	assert.NotContains(t, string(body), "secret text")
	assert.Contains(t, logs.String(), "secret text", "the log must keep the cause")
}

// logLines returns the lines of logs that carry the request ID of a response.
func logLines(t *testing.T, logs *bytes.Buffer, body map[string]any) []string {
	t.Helper()
	detail, _ := body["detail"].(string)
	var lines []string
	for line := range strings.Lines(logs.String()) {
		if id, ok := strings.CutPrefix(detail, "Something went wrong. Request ID: "); ok && !strings.Contains(line, id) {
			continue
		}
		lines = append(lines, line)
	}
	return lines
}

func TestRequestLog_ServerErrorOnce(t *testing.T) {
	defaultLog := captureLogs(t)
	h, logs := newErrorRouter(t, errorRoute{path: "/fail", err: fmt.Errorf("load team: %w", errors.New("connection reset"))})
	_, body := serve(t, h, http.MethodGet, "/fail", "")
	lines := logLines(t, logs, body)
	require.Len(t, lines, 1, logs.String())
	assert.Contains(t, lines[0], "level=ERROR")
	assert.Contains(t, lines[0], "load team: connection reset")
	assert.Equal(t, 1, strings.Count(logs.String(), "\n"), logs.String())
	assert.Empty(t, defaultLog.String())
}

func TestRequestLog_ClientErrorOnce(t *testing.T) {
	defaultLog := captureLogs(t)
	h, logs := newErrorRouter(t, errorRoute{path: "/missing", err: apierrors.NotFound("team not found")})
	w, _ := serve(t, h, http.MethodGet, "/missing", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Equal(t, 1, strings.Count(logs.String(), "\n"), logs.String())
	assert.Contains(t, logs.String(), "level=WARN")
	assert.Contains(t, logs.String(), "team not found")
	assert.Empty(t, defaultLog.String())
}

func TestRequestLog_ClientErrorKeepsCause(t *testing.T) {
	h, logs := newErrorRouter(t, errorRoute{path: "/taken", err: apierrors.Conflict("slug is taken").WithCause(errors.New("cause text"))})
	w, body := serve(t, h, http.MethodGet, "/taken", "")
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Equal(t, "slug is taken", body["detail"])
	assert.NotContains(t, w.Body.String(), "cause text")
	assert.Equal(t, 1, strings.Count(logs.String(), "\n"), logs.String())
	assert.Contains(t, logs.String(), "slug is taken")
	assert.Contains(t, logs.String(), "cause text", "the log must keep the cause")
}

// huma's field errors carry the value that was sent, such as a password.
func TestRequestLog_ValidationKeepsValuesOut(t *testing.T) {
	h, logs := newErrorRouter(t)
	w, body := serve(t, h, http.MethodPost, "/body", `{"name":"pw"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	require.Contains(t, body, "errors")
	assert.Equal(t, 1, strings.Count(logs.String(), "\n"), logs.String())
	assert.Contains(t, logs.String(), "expected length >= 3")
	assert.Contains(t, logs.String(), "body.name")
	assert.NotContains(t, logs.String(), ": pw", "the log must not have the value sent")
}

func TestRequestLog_PanicOnce(t *testing.T) {
	defaultLog := captureLogs(t)
	h, logs := newErrorRouter(t, errorRoute{path: "/panic", panic: true})
	w, body := serve(t, h, http.MethodGet, "/panic", "")
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.True(t, strings.HasPrefix(body["detail"].(string), "Something went wrong. Request ID: "), body["detail"])
	lines := logLines(t, logs, body)
	require.Len(t, lines, 1, logs.String())
	assert.Equal(t, 1, strings.Count(logs.String(), "\n"), logs.String())
	assert.Contains(t, lines[0], "level=ERROR")
	assert.Contains(t, lines[0], "boom")
	assert.Contains(t, lines[0], "goroutine", "the line must have the stack")
	assert.Empty(t, defaultLog.String())
}

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logs
}
