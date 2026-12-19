package http

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// WithoutDatabaseErrors returns errs without nils and database errors, and reports
// whether a database error was removed. Database errors name tables, columns and
// hosts, so they must not reach clients.
func WithoutDatabaseErrors(errs []error) (public []error, hidden bool) {
	for _, err := range errs {
		var pgErr *pgconn.PgError
		var connectErr *pgconn.ConnectError
		switch {
		case err == nil:
		case errors.As(err, &pgErr), errors.As(err, &connectErr):
			hidden = true
		default:
			public = append(public, err)
		}
	}
	return public, hidden
}
