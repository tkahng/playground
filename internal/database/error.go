package database

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

func IsUniqConstraintErr(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// IsLockTimeoutErr reports whether a statement gave up waiting for a lock.
func IsLockTimeoutErr(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "55P03"
}
