package humamiddleware

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/tkahng/playground/internal/contextstore"
)

func HumaChiMiddleware(mw func(http.Handler) http.Handler) func(ctx huma.Context, next func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		r, w := humachi.Unwrap(ctx)
		mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx = humachi.NewContext(ctx.Operation(), r, w)
			next(ctx)
		})).ServeHTTP(w, r)
	}
}

func HumaChiMiddlewares(mws ...func(http.Handler) http.Handler) []func(ctx huma.Context, next func(huma.Context)) {
	middlewares := []func(ctx huma.Context, next func(huma.Context)){}
	for _, mw := range mws {
		middlewares = append(middlewares, HumaChiMiddleware(mw))
	}
	return middlewares
}

func HumaOperationSecurityMiddleware() func(ctx huma.Context, next func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		opSec := ctx.Operation().Security
		if opSec == nil {
			next(ctx)
			return
		}
		r, w := humachi.Unwrap(ctx)
		rawCtx := r.Context()
		rawCtx = contextstore.SetContextOperationSecurity(rawCtx, opSec)
		r = r.WithContext(rawCtx)
		ctx = humachi.NewContext(ctx.Operation(), r, w)
		next(ctx)
	}
}

// RemoveMultipartFiles deletes the temp files of a parsed multipart form once
// the operation is done. net/http only cleans up the original request, not the
// copies our middlewares make with WithContext. Set it on the operation itself
// so it sees the same request that huma parses.
func RemoveMultipartFiles(ctx huma.Context, next func(huma.Context)) {
	r, _ := humachi.Unwrap(ctx)
	defer func() {
		if r.MultipartForm == nil {
			return
		}
		if err := r.MultipartForm.RemoveAll(); err != nil {
			slog.ErrorContext(r.Context(), "failed to remove multipart temp files", slog.Any("error", err))
		}
	}()
	next(ctx)
}

// RequestLimit gives an operation its own time limit, from now to the end of the response, instead
// of the server's. Set it on the operation itself, so that only requests that passed the sign-in
// check get it.
func RequestLimit(limit time.Duration) func(ctx huma.Context, next func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		r, w := humachi.Unwrap(ctx)
		control, deadline := http.NewResponseController(w), time.Now().Add(limit)
		if err := errors.Join(control.SetReadDeadline(deadline), control.SetWriteDeadline(deadline)); err != nil {
			slog.WarnContext(r.Context(), "failed to set the time limit of a request", slog.Any("error", err))
		}
		next(ctx)
	}
}
