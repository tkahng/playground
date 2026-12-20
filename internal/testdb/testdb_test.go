package testdb_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/testdb"
)

const templatePermission = "added by Main"

func TestMain(m *testing.M) {
	testdb.Main(m, func(ctx context.Context, db database.Dbx) error {
		return insertPermission(ctx, db, templatePermission)
	})
}

func insertUser(ctx context.Context, db database.Dbx, email string) error {
	_, err := db.Exec(ctx, "insert into auth.users (email) values ($1)", email)
	return err
}

func insertPermission(ctx context.Context, db database.Dbx, name string) error {
	_, err := db.Exec(ctx, "insert into auth.permissions (name) values ($1)", name)
	return err
}

func count(t *testing.T, ctx context.Context, db database.Dbx, sql string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRow(ctx, sql, args...).Scan(&n))
	return n
}

func databaseName(t *testing.T, ctx context.Context, db database.Dbx) string {
	t.Helper()
	var name string
	require.NoError(t, db.QueryRow(ctx, "select current_database()").Scan(&name))
	return name
}

func TestWithTx_RollsBack(t *testing.T) {
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		require.NoError(t, insertUser(ctx, db, "rollback@example.com"))
	})
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		assert.Equal(t, 0, count(t, ctx, db, "select count(*) from auth.users"))
	})
}

func TestWithTx_ReusesDatabase(t *testing.T) {
	var first, second string
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		first = databaseName(t, ctx, db)
	})
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		second = databaseName(t, ctx, db)
	})
	assert.Equal(t, first, second)
	assert.NotEqual(t, "playground_test", first)
}

func TestWithTx_Nested(t *testing.T) {
	testdb.WithTx(t, func(ctx context.Context, outer database.Dbx) {
		testdb.WithTx(t, func(ctx context.Context, inner database.Dbx) {
			assert.NotEqual(t, databaseName(t, ctx, outer), databaseName(t, ctx, inner))
		})
	})
}

func TestWithTx_SameUniqueValueInParallel(t *testing.T) {
	for i := range 8 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				user := func() { require.NoError(t, insertUser(ctx, db, "same@example.com")) }
				permission := func() { require.NoError(t, insertPermission(ctx, db, "same")) }
				if i%2 == 0 {
					user()
					permission()
				} else {
					permission()
					user()
				}
			})
		})
	}
}

func TestMain_SeedsTemplate(t *testing.T) {
	check := func(ctx context.Context, db database.Dbx) {
		assert.Equal(t, 1, count(t, ctx, db, "select count(*) from auth.permissions where name = $1", templatePermission))
	}
	testdb.WithTx(t, check)
	testdb.WithClone(t, check)
}

func TestWithClone_DropsDatabase(t *testing.T) {
	var name string
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		name = databaseName(t, ctx, db)
		require.NoError(t, insertUser(ctx, db, "clone@example.com"))
		assert.Equal(t, 1, count(t, ctx, db, "select count(*) from auth.users"))
	})
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		assert.Equal(t, 0, count(t, ctx, db, "select count(*) from pg_database where datname = $1", name))
	})
}

func TestFailInserts(t *testing.T) {
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testdb.FailInserts(t, db, "auth.users")
		var pgErr *pgconn.PgError
		require.ErrorAs(t, insertUser(ctx, db, "fails@example.com"), &pgErr)
		assert.Equal(t, "P0001", pgErr.Code)
	})
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		assert.NoError(t, insertUser(ctx, db, "works@example.com"))
	})
}

func TestWaitUntilBlocked(t *testing.T) {
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		const lock = "select pg_advisory_xact_lock(1)"
		first, err := db.BeginTx(ctx)
		require.NoError(t, err)
		defer first.Rollback(ctx) //nolint:errcheck
		_, err = first.Exec(ctx, lock)
		require.NoError(t, err)

		second := make(chan error, 1)
		go func() {
			_, err := db.Exec(ctx, lock)
			second <- err
		}()
		assert.True(t, testdb.WaitUntilBlocked(t, db, 1))
		assert.Empty(t, second, "the second lock must still be waiting")

		require.NoError(t, first.Rollback(ctx))
		assert.NoError(t, <-second)
	})
}
