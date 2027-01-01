package apis_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
)

// Old jobs are deleted, so an admin can open or save one that is already gone. That is "not
// found", and not a server error.
func TestAdminJobs_DeletedJob(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		header := adminHeader(t, testApi)
		jobs := testApi.App.Adapter().Job()
		job, err := jobs.CreateJob(ctx, &models.JobRow{
			ID:          uuid.New(),
			Kind:        "test",
			Payload:     []byte("{}"),
			Status:      models.JobStatusDone,
			RunAfter:    time.Now(),
			MaxAttempts: 3,
		})
		require.NoError(t, err)
		url := "/admin/jobs/" + job.ID.String()
		update := apis.JobUpdateDto{Kind: "test", Payload: "{}", Status: "failed", RunAfter: job.RunAfter, MaxAttempts: 3}

		// While the job exists, both requests work.
		assert.Equal(t, http.StatusOK, testApi.TestApi.Get(url, header).Code)
		res := testApi.TestApi.Put(url, header, update)
		require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())

		// After it is deleted, both say so.
		_, err = jobs.DeleteJob(ctx, &stores.JobFilter{Ids: []uuid.UUID{job.ID}})
		require.NoError(t, err)
		for _, res := range []*httptest.ResponseRecorder{
			testApi.TestApi.Get(url, header),
			testApi.TestApi.Put(url, header, update),
		} {
			assert.Equal(t, http.StatusNotFound, res.Code, res.Body.String())
		}
	})
}
