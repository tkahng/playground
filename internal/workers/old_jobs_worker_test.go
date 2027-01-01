package workers

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/jobs"
	"github.com/tkahng/playground/internal/testdb"
)

// fakeOldJobs says how many jobs were deleted, without a database.
type fakeOldJobs struct {
	deleted int64
	err     error
}

func (f fakeOldJobs) DeleteOldJobs(_ context.Context, _ int) (int64, error) {
	return f.deleted, f.err
}

// The sweep always plans its next run, also after an error. Otherwise old jobs would pile up
// again. When a full batch was deleted there is probably more, so the next run comes sooner.
func TestOldJobsWorker_PlansTheNextRun(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		jobs    fakeOldJobs
		wantGap time.Duration
	}{
		{"nothing left", fakeOldJobs{deleted: 3}, OldJobsSweepInterval},
		{"a full batch", fakeOldJobs{deleted: oldJobsBatchSize}, oldJobsNextBatchGap},
		{"an error", fakeOldJobs{err: errors.New("db down")}, OldJobsSweepInterval},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			enqueuer := &mockEnqueuer{}

			err := NewOldJobsWorker(tt.jobs, enqueuer).Work(context.Background(), &jobs.Job[OldJobsJobArgs]{})

			// The error is passed on, so that it is logged.
			assert.ErrorIs(t, err, tt.jobs.err)
			require.Len(t, enqueuer.enqueued, 1)
			assert.WithinDuration(t, time.Now().Add(tt.wantGap), enqueuer.enqueued[0].RunAfter, 10*time.Second)
		})
	}
}

// Runs the sweep through the real queue: it deletes an old job, and its own row waits for the
// next run.
func TestOldJobsWorker_RunsInTheQueue(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		manager := jobs.NewDbJobManager(db)
		jobs.RegisterWorker(manager, NewOldJobsWorker(manager, manager))
		_, err := db.Exec(ctx, `INSERT INTO app.jobs (kind, status, updated_at)
			VALUES ('old', 'done', clock_timestamp() - interval '8 days')`)
		require.NoError(t, err)

		// The app does this when it starts, and then polls.
		require.NoError(t, SeedOldJobsJob(ctx, manager))
		require.NoError(t, manager.PollOnce(ctx))

		left, err := database.QueryManySingleColumn[string](ctx, db, `SELECT kind || ' ' || status FROM app.jobs
			WHERE run_after > clock_timestamp() OR kind <> 'old_jobs_sweep'`)
		require.NoError(t, err)
		assert.Equal(t, []string{"old_jobs_sweep pending"}, left)
	})
}
