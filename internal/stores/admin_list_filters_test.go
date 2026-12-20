package stores_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/mapper"
	"github.com/tkahng/playground/internal/tools/types"
)

// Fails the query if it reaches the database.
const sortExpression = "id, (select 1/0)"

func TestListRoles_Sort(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		store := stores.NewStorageAdapter(db).Rbac()
		for _, name := range []string{"b", "a", "c"} {
			_, err := store.CreateRole(ctx, &stores.CreateRoleDto{Name: name})
			require.NoError(t, err)
		}
		roles, err := store.ListRoles(ctx, &stores.RoleListFilter{SortParams: stores.SortParams{SortBy: "name", SortOrder: "desc"}})
		require.NoError(t, err)
		assert.Equal(t, []string{"c", "b", "a"}, mapper.Map(roles, func(r *models.Role) string { return r.Name }))

		roles, err = store.ListRoles(ctx, &stores.RoleListFilter{SortParams: stores.SortParams{SortBy: sortExpression, SortOrder: "asc"}})
		require.NoError(t, err)
		assert.Len(t, roles, 3)
	})
}

func TestListPlanFeatures_Sort(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewStorageAdapter(db)
		for i, id := range []string{"prod_low", "prod_high"} {
			require.NoError(t, adapter.Product().UpsertProduct(ctx, &models.StripeProduct{ID: id, Active: true, Name: id, Metadata: map[string]string{}}))
			_, err := adapter.PlanFeatures().Upsert(ctx, &models.PlanFeatures{StripeProductID: id, DailyAiTokens: int64(i + 1)})
			require.NoError(t, err)
		}
		plans, err := adapter.PlanFeatures().List(ctx, &stores.PlanFeaturesFilter{SortParams: stores.SortParams{SortBy: "daily_ai_tokens", SortOrder: "desc"}})
		require.NoError(t, err)
		assert.Equal(t, []string{"prod_high", "prod_low"}, mapper.Map(plans, func(p *models.PlanFeatures) string { return p.StripeProductID }))

		plans, err = adapter.PlanFeatures().List(ctx, &stores.PlanFeaturesFilter{SortParams: stores.SortParams{SortBy: sortExpression, SortOrder: "asc"}})
		require.NoError(t, err)
		assert.Len(t, plans, 2)
	})
}

func TestFindJobs_ByAttempts(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		store := stores.NewStorageAdapter(db).Job()
		for i, kind := range []string{"new", "retried", "failing"} {
			_, err := store.CreateJob(ctx, &models.JobRow{
				Kind: kind, Payload: []byte("{}"), Status: models.JobStatusPending, RunAfter: time.Now(), Attempts: int64(i), MaxAttempts: 5,
			})
			require.NoError(t, err)
		}
		filter := &stores.JobFilter{Attempt: types.OptionalParam[int64]{Value: 1, IsSet: true}}
		jobs, err := store.FindJobs(ctx, filter)
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"retried", "failing"}, mapper.Map(jobs, func(j *models.JobRow) string { return j.Kind }))
		count, err := store.CountJobs(ctx, filter)
		require.NoError(t, err)
		assert.Equal(t, int64(2), count)
	})
}
