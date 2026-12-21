package middleware

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/go-chi/httplog/v3"
	apphttp "github.com/tkahng/playground/internal/tools/http"
)

// RecovererMiddleware turns a panic into a 500. The panic and its stack go on the
// request's log line.
func RecovererMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rvr := recover(); rvr != nil {
					if rvr == http.ErrAbortHandler {
						// we don't recover http.ErrAbortHandler so the response
						// to the client is aborted, this should not be logged
						panic(rvr)
					}

					err := fmt.Errorf("panic: %v", rvr)
					httplog.SetAttrs(r.Context(), slog.String("stack", string(debug.Stack())))
					if r.Header.Get("Connection") != "Upgrade" {
						apphttp.WriteErr(w, r, http.StatusInternalServerError, "", err)
					} else {
						httplog.SetError(r.Context(), err)
					}
				}
			}()

			next.ServeHTTP(w, r)
		}

		return http.HandlerFunc(fn)
	}
}
