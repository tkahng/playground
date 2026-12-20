package database_test

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
)

// Run with -race.
func TestPool_DecodesEnumsConcurrently(t *testing.T) {
	ctx := context.Background()
	db, err := database.CreateNewQueriesContext(ctx, conf.ZeroEnvConfig().Db.GetDatabaseURL())
	require.NoError(t, err)
	defer db.Close()

	// Open every connection first, so that all of them read their first value together.
	var ready, done sync.WaitGroup
	start := make(chan struct{})
	for range 4 {
		tx, err := db.BeginTx(ctx)
		require.NoError(t, err)
		defer tx.Rollback(ctx) //nolint:errcheck
		ready.Add(1)
		done.Go(func() {
			ready.Done()
			<-start
			rows, err := tx.Query(ctx, "select enum_range(null::auth.providers) from generate_series(1, 50)")
			if !assert.NoError(t, err) {
				return
			}
			defer rows.Close()
			for rows.Next() {
				var providers []models.Providers
				if !assert.NoError(t, rows.Scan(&providers)) {
					return
				}
				assert.Contains(t, providers, models.ProvidersCredentials)
			}
			assert.NoError(t, rows.Err())
		})
	}
	ready.Wait()
	close(start)
	done.Wait()
}
