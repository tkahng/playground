package apis

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/httplog/v3"
	appHttp "github.com/tkahng/playground/internal/tools/http"
)

// Huma copies the errors it is given into the response. These hooks decide what the
// client sees with appHttp.PublicError, which keeps the cause in the log.
func init() {
	// huma's NewErrorWithContext only calls NewError. Both hooks call the original
	// NewError, so an error is not decided on twice.
	newError := huma.NewError

	// Used by huma.Error* in handlers. There is no request here, so a 5xx is logged on
	// its own line, without the request ID.
	huma.NewError = func(status int, msg string, errs ...error) huma.StatusError {
		status, public, publicErrs := appHttp.PublicError(context.Background(), status, msg, errs)
		if status >= http.StatusInternalServerError {
			slog.Error("server error", slog.Int("status", status), slog.String("detail", public), slog.Any("error", appHttp.LogError(errs)))
		}
		return newError(status, public, publicErrs...)
	}
	// Used for errors that handlers return as they are. It has the request context,
	// so the cause goes on the request's log line.
	huma.NewErrorWithContext = func(ctx huma.Context, status int, msg string, errs ...error) huma.StatusError {
		status, msg, errs = appHttp.PublicError(ctx.Context(), status, msg, errs)
		return newError(status, msg, errs...)
	}
}

// LogReturnedError is a huma transformer that puts an error a handler returned with its
// own status, such as an apierrors.AppError, on the request's log line. Errors made by
// huma.NewError and NewErrorWithContext are attached there already.
func LogReturnedError(ctx huma.Context, status string, v any) (any, error) {
	if err, ok := v.(error); ok {
		if _, made := v.(*huma.ErrorModel); !made {
			// An AppError's text is only its message: add the cause it wraps.
			if cause := errors.Unwrap(err); cause != nil {
				err = fmt.Errorf("%s: %w", err.Error(), cause)
			}
			httplog.SetError(ctx.Context(), err)
		}
	}
	return v, nil
}
