package workers

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/database/repository"
	"github.com/tkahng/playground/internal/jobs"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/testdb"
)

// mockRematchSvc wraps mockRpsGameService to track ExpireRematches calls separately.
type mockRematchSvc struct {
	calls     int
	processed int
	err       error
}

func (m *mockRematchSvc) ExpireGamesAndRefundBets(_ context.Context) (int, error) {
	return 0, nil
}

func (m *mockRematchSvc) ExpireRematches(_ context.Context) (int, error) {
	m.calls++
	return m.processed, m.err
}

func makeRematchJob() *jobs.Job[RpsRematchExpiryJobArgs] {
	return &jobs.Job[RpsRematchExpiryJobArgs]{
		JobRow: &models.JobRow{},
		Args:   RpsRematchExpiryJobArgs{},
	}
}

func TestRpsRematchExpiryWorker_Work_Success_ReEnqueues(t *testing.T) {
	t.Parallel()
	svc := &mockRematchSvc{processed: 2}
	enq := &mockEnqueuer{}
	worker := NewRpsRematchExpiryWorker(svc, enq)

	if err := worker.Work(context.Background(), makeRematchJob()); err != nil {
		t.Fatalf("Work() error = %v", err)
	}

	if svc.calls != 1 {
		t.Errorf("ExpireRematches called %d times, want 1", svc.calls)
	}
	if len(enq.enqueued) != 1 {
		t.Fatalf("re-enqueue count = %d, want 1", len(enq.enqueued))
	}

	next := enq.enqueued[0]
	if next.Args.Kind() != RpsRematchExpirySweepKind {
		t.Errorf("re-enqueued kind = %q, want %q", next.Args.Kind(), RpsRematchExpirySweepKind)
	}

	wantAfter := time.Now().Add(RpsRematchExpirySweepInterval)
	delta := next.RunAfter.Sub(wantAfter)
	if delta < -2*time.Second || delta > 2*time.Second {
		t.Errorf("re-enqueued RunAfter delta = %v, want within ±2s", delta)
	}

	if next.UniqueKey == nil || *next.UniqueKey != RpsRematchExpirySweepKind {
		t.Errorf("re-enqueued UniqueKey = %v, want %q", next.UniqueKey, RpsRematchExpirySweepKind)
	}
	// With one attempt, a sweep that couldn't queue its next run would stop until the app restarts.
	if next.MaxAttempts < 2 {
		t.Errorf("re-enqueued MaxAttempts = %d, want more than 1", next.MaxAttempts)
	}
}

func TestRpsRematchExpiryWorker_Work_ZeroExpired_StillReEnqueues(t *testing.T) {
	t.Parallel()
	svc := &mockRematchSvc{processed: 0}
	enq := &mockEnqueuer{}
	worker := NewRpsRematchExpiryWorker(svc, enq)

	if err := worker.Work(context.Background(), makeRematchJob()); err != nil {
		t.Fatalf("Work() error = %v", err)
	}
	if len(enq.enqueued) != 1 {
		t.Errorf("re-enqueue count = %d, want 1 even when nothing expired", len(enq.enqueued))
	}
}

// One failed sweep must not stop the later ones.
func TestRpsRematchExpiryWorker_Work_ServiceError_StillReEnqueues(t *testing.T) {
	t.Parallel()
	svc := &mockRematchSvc{err: errors.New("db failure")}
	enq := &mockEnqueuer{}
	worker := NewRpsRematchExpiryWorker(svc, enq)

	// The error is still returned, so the poller knows that the sweep failed.
	err := worker.Work(context.Background(), makeRematchJob())
	if err == nil {
		t.Fatal("Work() expected error, got nil")
	}

	// The next sweep is queued anyway.
	if len(enq.enqueued) != 1 {
		t.Errorf("re-enqueue count = %d, want 1 on service error", len(enq.enqueued))
	}
}

// If the next sweep can't be queued, Work returns the error. The poller then tries again, so the
// schedule isn't lost.
func TestRpsRematchExpiryWorker_Work_EnqueueError_IsRetried(t *testing.T) {
	t.Parallel()
	svc := &mockRematchSvc{processed: 1}
	enq := &mockEnqueuer{err: errors.New("enqueue failed")}
	worker := NewRpsRematchExpiryWorker(svc, enq)

	if err := worker.Work(context.Background(), makeRematchJob()); err == nil {
		t.Error("Work() returned nil, want the enqueue error")
	}
}

func TestSeedRpsRematchExpiryJob_InsertsJobWithCorrectKind(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		manager := jobs.NewDbJobManager(db)

		if err := SeedRpsRematchExpiryJob(ctx, manager); err != nil {
			t.Fatalf("SeedRpsRematchExpiryJob() error = %v", err)
		}

		rows, err := repository.Job.Get(ctx, db, &map[string]any{
			"kind": map[string]any{"_eq": RpsRematchExpirySweepKind},
		}, nil, nil, nil)
		if err != nil {
			t.Fatalf("get job rows: %v", err)
		}
		if len(rows) != 1 {
			t.Fatalf("job count = %d, want 1", len(rows))
		}
		if rows[0].Kind != RpsRematchExpirySweepKind {
			t.Errorf("job kind = %q, want %q", rows[0].Kind, RpsRematchExpirySweepKind)
		}
		if rows[0].UniqueKey == nil || *rows[0].UniqueKey != RpsRematchExpirySweepKind {
			t.Errorf("job UniqueKey = %v, want %q", rows[0].UniqueKey, RpsRematchExpirySweepKind)
		}
	})
}

func TestSeedRpsRematchExpiryJob_Idempotent(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		manager := jobs.NewDbJobManager(db)
		for range 3 {
			if err := SeedRpsRematchExpiryJob(ctx, manager); err != nil {
				t.Fatalf("SeedRpsRematchExpiryJob() error = %v", err)
			}
		}
		rows, err := repository.Job.Get(ctx, db, &map[string]any{
			"kind": map[string]any{"_eq": RpsRematchExpirySweepKind},
		}, nil, nil, nil)
		if err != nil {
			t.Fatalf("get job rows: %v", err)
		}
		if len(rows) != 1 {
			t.Errorf("job count = %d, want 1 (idempotent)", len(rows))
		}
	})
}

// Runs the sweep through the real queue: after one run, the same job waits for its next one.
func TestRpsRematchExpiryWorker_Integration_SelfScheduling(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		svc := &mockRematchSvc{processed: 1}
		manager := jobs.NewDbJobManager(db)
		dispatcher := jobs.NewDispatcher()
		poller := jobs.NewDbPoller(jobs.NewDbJobStore(db), dispatcher, jobs.WithSize(1), jobs.WithTimeout(5))

		worker := NewRpsRematchExpiryWorker(svc, manager)
		jobs.RegisterWorker(dispatcher, worker)

		// Queue the first sweep, and let the poller run it once.
		if err := SeedRpsRematchExpiryJob(ctx, manager); err != nil {
			t.Fatalf("SeedRpsRematchExpiryJob() error = %v", err)
		}

		if err := poller.PollOnce(ctx); err != nil {
			t.Fatalf("PollOnce() error = %v", err)
		}

		if svc.calls != 1 {
			t.Errorf("ExpireRematches called %d times, want 1", svc.calls)
		}

		rows, err := repository.Job.Get(ctx, db, &map[string]any{
			"kind":       map[string]any{"_eq": RpsRematchExpirySweepKind},
			"unique_key": map[string]any{"_eq": RpsRematchExpirySweepKind},
		}, nil, nil, nil)
		if err != nil {
			t.Fatalf("find re-enqueued job: %v", err)
		}
		// The sweep has one row, which it uses again. It must be waiting, not done.
		if len(rows) != 1 {
			t.Fatalf("job count = %d, want 1", len(rows))
		}
		if rows[0].Status != models.JobStatusPending {
			t.Errorf("job status = %q, want %q", rows[0].Status, models.JobStatusPending)
		}
		// The time is the next run's, not that of the run that just ended.
		if !rows[0].RunAfter.After(time.Now()) {
			t.Errorf("next run = %v, want a time in the future", rows[0].RunAfter)
		}
	})
}
