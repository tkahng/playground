package http

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/httplog/v3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/tkahng/playground/internal/database"
)

// plainErrorMessage is the message huma gives an error that has no status. A 5xx with
// it, or with no message, gets one that names the request instead.
const plainErrorMessage = "unexpected error occurred"

// PublicError decides what a client sees for an error response. For a 5xx it attaches
// errs to the request log and returns no errors.
func PublicError(ctx context.Context, status int, msg string, errs []error) (int, string, []error) {
	if status == http.StatusInternalServerError {
		for _, err := range errs {
			if _, ok := database.IsConflict(err); ok {
				status, msg = http.StatusConflict, "already exists"
				break
			}
			if database.IsLockTimeout(err) {
				status, msg = http.StatusServiceUnavailable, "busy, try again"
				break
			}
		}
	}
	httplog.SetError(ctx, LogError(errs))
	if status >= http.StatusInternalServerError {
		if msg == "" || msg == plainErrorMessage {
			msg = "Something went wrong. Request ID: " + chimiddleware.GetReqID(ctx)
		}
		return status, msg, nil
	}
	return status, msg, withoutDatabaseErrors(errs)
}

// withoutDatabaseErrors returns errs without nils and database errors. Database errors
// name tables, columns and hosts, so they must not reach clients.
func withoutDatabaseErrors(errs []error) []error {
	var public []error
	for _, err := range errs {
		var pgErr *pgconn.PgError
		var connectErr *pgconn.ConnectError
		var scanErr pgx.ScanArgError
		var networkErr *net.OpError // a dropped connection
		switch {
		case err == nil:
		case errors.As(err, &pgErr), errors.As(err, &connectErr),
			errors.As(err, &scanErr), errors.As(err, &networkErr):
		default:
			public = append(public, err)
		}
	}
	return public
}

// LogError joins errs for a log line. huma's field errors carry the value that was
// sent, which can be a password, so only their message and location are kept.
func LogError(errs []error) error {
	logged := make([]error, 0, len(errs))
	for _, err := range errs {
		var humaDetail huma.ErrorDetailer
		var detail ErrorDetailer
		switch {
		case err == nil:
		case errors.As(err, &humaDetail):
			d := humaDetail.ErrorDetail()
			logged = append(logged, withoutValue(d.Message, d.Location))
		case errors.As(err, &detail):
			d := detail.ErrorDetail()
			logged = append(logged, withoutValue(d.Message, d.Location))
		default:
			logged = append(logged, err)
		}
	}
	return errors.Join(logged...)
}

func withoutValue(message, location string) error {
	if location == "" {
		return errors.New(message)
	}
	return fmt.Errorf("%s (%s)", message, location)
}
