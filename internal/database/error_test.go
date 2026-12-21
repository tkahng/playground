package database_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/testdb"
)

const insertUser = "insert into auth.users (email) values ($1) returning id"

// duplicateEmailErr returns the error of a real unique violation on auth.users.
func duplicateEmailErr(t *testing.T, ctx context.Context, db database.Dbx) error {
	t.Helper()
	_, err := db.Exec(ctx, insertUser, "conflict@example.com")
	require.NoError(t, err)
	_, err = db.Exec(ctx, insertUser, "conflict@example.com")
	require.Error(t, err)
	return err
}

func TestIsConflict(t *testing.T) {
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		err := duplicateEmailErr(t, ctx, db)

		constraint, ok := database.IsConflict(err)
		assert.True(t, ok)
		assert.Equal(t, "users_email_key", constraint)

		wrapped := fmt.Errorf("create user: %w", fmt.Errorf("insert: %w", err))
		constraint, ok = database.IsConflict(wrapped)
		assert.True(t, ok, "found through wraps")
		assert.Equal(t, "users_email_key", constraint)
	})

	for _, err := range []error{nil, errors.New("x")} {
		constraint, ok := database.IsConflict(err)
		assert.False(t, ok)
		assert.Empty(t, constraint)
	}
}

func TestIsLockTimeout(t *testing.T) {
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		var id uuid.UUID
		require.NoError(t, db.QueryRow(ctx, insertUser, "locked@example.com").Scan(&id))

		holder, err := db.BeginTx(ctx)
		require.NoError(t, err)
		defer func() { _ = holder.Rollback(ctx) }()
		_, err = holder.Exec(ctx, "select id from auth.users where id = $1 for update", id)
		require.NoError(t, err)

		waiter, err := db.BeginTx(ctx)
		require.NoError(t, err)
		defer func() { _ = waiter.Rollback(ctx) }()
		_, err = waiter.Exec(ctx, "set local lock_timeout = '50ms'")
		require.NoError(t, err)
		_, err = waiter.Exec(ctx, "select id from auth.users where id = $1 for update", id)
		require.Error(t, err)

		assert.True(t, database.IsLockTimeout(err))
		assert.True(t, database.IsLockTimeout(fmt.Errorf("lock user: %w", err)), "found through wraps")
	})

	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		assert.False(t, database.IsLockTimeout(duplicateEmailErr(t, ctx, db)))
	})
	assert.False(t, database.IsLockTimeout(nil))
	assert.False(t, database.IsLockTimeout(errors.New("x")))
}
