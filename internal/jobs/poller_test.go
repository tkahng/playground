package jobs

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

func TestPoller_Run(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, dbx database.Dbx) {
		t.Run("Poller.Run", func(t *testing.T) {
			wg := &sync.WaitGroup{}
			args := EmailJobArgs{
				Recipient: "fail@example.com",
				Subject:   uuid.NewString(),
				Body:      "test email body",
			}
			testJobs := setupJobs(dbx)
			testJobs.Worker.WorkFunc = func(ctx context.Context, job *Job[EmailJobArgs]) error {
				testJobs.Worker.Job = job
				testJobs.Worker.Success = true
				return nil
			}
			testJobs.UseWg(wg)
			wg.Add(1)

			ctx, cancel := context.WithCancel(ctx)
			defer cancel()

			go func() {
				ServeWithPoller(ctx, testJobs.Poller)
			}()

			if err := testJobs.Manager.Enqueue(ctx, &EnqueueParams{
				Args:        args,
				RunAfter:    time.Now(),
				MaxAttempts: 1,
			}); err != nil {
				t.Errorf("Poller.Run() enqueue error = %v", err)
			}

			wg.Wait()
			if !testJobs.Worker.Success {
				t.Errorf("Poller.Run() job success = %v", testJobs.Worker.Success)
			}
			cancel()
		})
	})
}

type removedJobArgs struct{}

func (removedJobArgs) Kind() string { return "removed_job" }

// A job kind can be removed while jobs of that kind are still queued.
func TestPoller_JobWithoutWorkerDoesNotStopOthers(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, dbx database.Dbx) {
		testJobs := setupJobs(dbx)
		worked := false
		testJobs.Worker.WorkFunc = func(ctx context.Context, job *Job[EmailJobArgs]) error {
			worked = true
			return nil
		}
		start := time.Now()
		for i, args := range []JobArgs{removedJobArgs{}, EmailJobArgs{}} {
			if err := testJobs.Manager.Enqueue(ctx, &EnqueueParams{
				Args: args, RunAfter: start.Add(time.Duration(i-10) * time.Second), MaxAttempts: 1,
			}); err != nil {
				t.Fatal(err)
			}
		}
		for range 2 {
			if err := testJobs.Poller.PollOnce(ctx); err != nil {
				t.Fatalf("PollOnce() error = %v", err)
			}
		}
		if !worked {
			t.Error("the job after the removed one did not run")
		}
		var status string
		if err := dbx.QueryRow(ctx, `SELECT status FROM app.jobs WHERE kind = 'removed_job'`).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status != "failed" {
			t.Errorf("removed job status = %q, want failed", status)
		}
	})
}

// A job that uses up its time limit still has to save its result, or it stays stuck.
func TestPoller_TimedOutJobIsRetried(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, dbx database.Dbx) {
		testJobs := setupJobs(dbx)
		testJobs.Worker.WorkFunc = func(ctx context.Context, job *Job[EmailJobArgs]) error {
			<-ctx.Done()
			return ctx.Err()
		}
		require.NoError(t, testJobs.Manager.Enqueue(ctx, &EnqueueParams{
			Args: EmailJobArgs{}, RunAfter: time.Now(), MaxAttempts: 3,
		}))

		require.NoError(t, testJobs.Poller.PollOnce(ctx))

		var status models.JobStatus
		require.NoError(t, dbx.QueryRow(ctx, "SELECT status FROM app.jobs").Scan(&status))
		assert.Equal(t, models.JobStatusPending, status)
	})
}

func TestPoller_RunsStuckJob(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, dbx database.Dbx) {
		testJobs := setupJobs(dbx)
		worked := false
		testJobs.Worker.WorkFunc = func(ctx context.Context, job *Job[EmailJobArgs]) error {
			worked = true
			return nil
		}
		_, err := dbx.Exec(ctx, `
			INSERT INTO app.jobs (kind, payload, status, attempts, max_attempts, updated_at)
			VALUES ($1, '{}', 'processing', 1, 3, clock_timestamp() - interval '6 minutes')
		`, EmailJobArgs{}.Kind())
		require.NoError(t, err)

		require.NoError(t, testJobs.Poller.PollOnce(ctx))

		assert.True(t, worked)
		var status models.JobStatus
		require.NoError(t, dbx.QueryRow(ctx, "SELECT status FROM app.jobs").Scan(&status))
		assert.Equal(t, models.JobStatusDone, status)
	})
}

type TestJobService struct {
	Manager    JobManager
	Adapter    stores.StorageAdapterInterface
	Store      JobStore
	Dispatcher Dispatcher
	Poller     *DbPoller
	Worker     *EmailWorker
	Job        *Job[EmailJobArgs]
	Wg         *sync.WaitGroup
}

func (s *TestJobService) UseWg(wg *sync.WaitGroup) {
	s.Wg = wg
	s.Worker.Wg = wg
}

func (s *TestJobService) Clear() {
	s.Wg = nil
	s.Worker.Clear()
}

// type

func setupJobs(dbx database.Dbx) *TestJobService {
	adapter := stores.NewStorageAdapter(dbx)
	store := NewDbJobStore(dbx)
	dispatcher := NewDispatcher()
	poller := NewDbPoller(store, dispatcher,
		WithIntervalMs(100), // 100 ms
		WithSize(1),
		WithTimeout(2),
	)

	emailWorker := &EmailWorker{}
	manager := &DbJobManager{
		store:      store,
		poller:     poller,
		dispatcher: dispatcher,
	}
	RegisterWorker(dispatcher, emailWorker)
	return &TestJobService{
		Manager:    manager,
		Adapter:    adapter,
		Store:      store,
		Dispatcher: dispatcher,
		Poller:     poller,
		Worker:     emailWorker,
	}
}
