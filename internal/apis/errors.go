package apis

import (
	"context"
	"errors"
	"log/slog"

	"github.com/danielgtaylor/huma/v2"
	appHttp "github.com/tkahng/playground/internal/tools/http"
)

// Huma copies the errors it is given into the response. These hooks keep database
// errors out of it and log them instead.
func init() {
	newError, newErrorWithContext := huma.NewError, huma.NewErrorWithContext

	huma.NewError = func(status int, msg string, errs ...error) huma.StatusError {
		return newError(status, msg, hideDatabaseErrors(context.Background(), msg, errs)...)
	}
	// Used for errors that handlers return as they are. It has the request context,
	// so the log entry includes the request ID.
	huma.NewErrorWithContext = func(ctx huma.Context, status int, msg string, errs ...error) huma.StatusError {
		return newErrorWithContext(ctx, status, msg, hideDatabaseErrors(ctx.Context(), msg, errs)...)
	}
}

func hideDatabaseErrors(ctx context.Context, msg string, errs []error) []error {
	public, hidden := appHttp.WithoutDatabaseErrors(errs)
	if hidden {
		slog.ErrorContext(ctx, "internal error hidden from response", slog.String("detail", msg), slog.Any("error", errors.Join(errs...)))
	}
	return public
}
