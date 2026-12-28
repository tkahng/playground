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

// --- mocks ---

type mockRpsGameService struct {
	calls     int
	processed int
	err       error
}

func (m *mockRpsGameService) ExpireGamesAndRefundBets(_ context.Context) (int, error) {
	m.calls++
	return m.processed, m.err
}

func (m *mockRpsGameService) ExpireRematches(_ context.Context) (int, error) {
	return 0, nil
}

type mockEnqueuer struct {
	enqueued []*jobs.EnqueueParams
	err      error
}

func (m *mockEnqueuer) Enqueue(_ context.Context, p *jobs.EnqueueParams) error {
	if m.err != nil {
		return m.err
	}
	m.enqueued = append(m.enqueued, p)
	return nil
}

func (m *mockEnqueuer) EnqueueMany(_ context.Context, params ...*jobs.EnqueueParams) error {
	for _, p := range params {
		m.enqueued = append(m.enqueued, p)
	}
	return nil
}

// makeJob returns a minimal *jobs.Job[RpsGameExpiryJobArgs] for test use.
func makeJob() *jobs.Job[RpsGameExpiryJobArgs] {
	return &jobs.Job[RpsGameExpiryJobArgs]{
		JobRow: &models.JobRow{},
		Args:   RpsGameExpiryJobArgs{},
	}
}

// --- RpsGameExpiryWorker.Work ---

func TestRpsGameExpiryWorker_Work_Success_ReEnqueues(t *testing.T) {
	t.Parallel()
	svc := &mockRpsGameService{processed: 3}
	enq := &mockEnqueuer{}
	worker := NewRpsGameExpiryWorker(svc, enq)

	if err := worker.Work(context.Background(), makeJob()); err != nil {
		t.Fatalf("Work() error = %v", err)
	}

	if svc.calls != 1 {
		t.Errorf("ExpireGamesAndRefundBets called %d times, want 1", svc.calls)
	}

	// Must re-enqueue exactly once.
	if len(enq.enqueued) != 1 {
		t.Fatalf("re-enqueue count = %d, want 1", len(enq.enqueued))
	}

	next := enq.enqueued[0]

	// Kind must match.
	if next.Args.Kind() != RpsGameExpirySweepKind {
		t.Errorf("re-enqueued job kind = %q, want %q", next.Args.Kind(), RpsGameExpirySweepKind)
	}

	// RunAfter must be approximately now + interval.
	wantAfter := time.Now().Add(RpsGameExpirySweepInterval)
	delta := next.RunAfter.Sub(wantAfter)
	if delta < -2*time.Second || delta > 2*time.Second {
		t.Errorf("re-enqueued RunAfter = %v, want ~%v (delta %v)", next.RunAfter, wantAfter, delta)
	}

	// UniqueKey must be set.
	if next.UniqueKey == nil || *next.UniqueKey != RpsGameExpirySweepKind {
		t.Errorf("re-enqueued UniqueKey = %v, want %q", next.UniqueKey, RpsGameExpirySweepKind)
	}

	// With one attempt, a sweep that couldn't queue its next run would stop until the app restarts.
	if next.MaxAttempts < 2 {
		t.Errorf("re-enqueued MaxAttempts = %d, want more than 1", next.MaxAttempts)
	}
}

func TestRpsGameExpiryWorker_Work_ZeroProcessed_StillReEnqueues(t *testing.T) {
	t.Parallel()
	svc := &mockRpsGameService{processed: 0}
	enq := &mockEnqueuer{}
	worker := NewRpsGameExpiryWorker(svc, enq)

	if err := worker.Work(context.Background(), makeJob()); err != nil {
		t.Fatalf("Work() error = %v", err)
	}

	// Even when nothing expired, the next sweep must be scheduled.
	if len(enq.enqueued) != 1 {
		t.Errorf("re-enqueue count = %d, want 1 (sweep should always re-schedule)", len(enq.enqueued))
	}
}

// One failed sweep must not stop the later ones.
func TestRpsGameExpiryWorker_Work_ServiceError_StillReEnqueues(t *testing.T) {
	t.Parallel()
	svc := &mockRpsGameService{err: errors.New("db down")}
	enq := &mockEnqueuer{}
	worker := NewRpsGameExpiryWorker(svc, enq)

	// The error is still returned, so the poller knows that the sweep failed.
	err := worker.Work(context.Background(), makeJob())
	if err == nil {
		t.Fatal("Work() expected error, got nil")
	}
	if err.Error() != "db down" {
		t.Errorf("Work() error = %q, want %q", err.Error(), "db down")
	}

	// The next sweep is queued anyway.
	if len(enq.enqueued) != 1 {
		t.Errorf("re-enqueue count = %d, want 1 on service error", len(enq.enqueued))
	}
}

// If the next sweep can't be queued, Work returns the error. The poller then tries again, so the
// schedule isn't lost.
func TestRpsGameExpiryWorker_Work_EnqueueError_IsRetried(t *testing.T) {
	t.Parallel()
	svc := &mockRpsGameService{processed: 1}
	enq := &mockEnqueuer{err: errors.New("enqueue failed")}
	worker := NewRpsGameExpiryWorker(svc, enq)

	if err := worker.Work(context.Background(), makeJob()); err == nil {
		t.Error("Work() returned nil, want the enqueue error")
	}
}

// --- SeedRpsGameExpiryJob ---

func TestSeedRpsGameExpiryJob_InsertsJobWithCorrectKind(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		manager := jobs.NewDbJobManager(db)

		if err := SeedRpsGameExpiryJob(ctx, manager); err != nil {
			t.Fatalf("SeedRpsGameExpiryJob() error = %v", err)
		}

		rows, err := repository.Job.Get(ctx, db, &map[string]any{
			"kind": map[string]any{"_eq": RpsGameExpirySweepKind},
		}, nil, nil, nil)
		if err != nil {
			t.Fatalf("get job rows: %v", err)
		}
		if len(rows) != 1 {
			t.Fatalf("job count = %d, want 1", len(rows))
		}
		if rows[0].Kind != RpsGameExpirySweepKind {
			t.Errorf("job kind = %q, want %q", rows[0].Kind, RpsGameExpirySweepKind)
		}
		if rows[0].UniqueKey == nil || *rows[0].UniqueKey != RpsGameExpirySweepKind {
			t.Errorf("job UniqueKey = %v, want %q", rows[0].UniqueKey, RpsGameExpirySweepKind)
		}
		// The first sweep needs more than one attempt too, for the same reason as the later ones.
		if rows[0].MaxAttempts < 2 {
			t.Errorf("job MaxAttempts = %d, want more than 1", rows[0].MaxAttempts)
		}
	})
}

func TestSeedRpsGameExpiryJob_Idempotent(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		manager := jobs.NewDbJobManager(db)

		// Two calls should not create two rows.
		for range 2 {
			if err := SeedRpsGameExpiryJob(ctx, manager); err != nil {
				t.Fatalf("SeedRpsGameExpiryJob() error = %v", err)
			}
		}

		rows, err := repository.Job.Get(ctx, db, &map[string]any{
			"kind": map[string]any{"_eq": RpsGameExpirySweepKind},
		}, nil, nil, nil)
		if err != nil {
			t.Fatalf("get job rows: %v", err)
		}
		if len(rows) != 1 {
			t.Errorf("job count = %d, want 1 (idempotent seed)", len(rows))
		}
	})
}

// --- Integration: seed → poller executes → re-enqueue appears in DB ---

// Runs the sweep through the real queue: after one run, the same job waits for its next one.
func TestRpsGameExpiryWorker_Integration_SelfScheduling(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		svc := &mockRpsGameService{processed: 2}

		manager := jobs.NewDbJobManager(db)
		dispatcher := jobs.NewDispatcher()
		poller := jobs.NewDbPoller(jobs.NewDbJobStore(db), dispatcher, jobs.WithSize(1), jobs.WithTimeout(5))

		worker := NewRpsGameExpiryWorker(svc, manager)
		jobs.RegisterWorker(dispatcher, worker)

		// Seed the first job.
		if err := SeedRpsGameExpiryJob(ctx, manager); err != nil {
			t.Fatalf("SeedRpsGameExpiryJob() error = %v", err)
		}

		if err := poller.PollOnce(ctx); err != nil {
			t.Fatalf("PollOnce() error = %v", err)
		}

		// Service should have been called.
		if svc.calls != 1 {
			t.Errorf("ExpireGamesAndRefundBets called %d times, want 1", svc.calls)
		}

		rows, err := repository.Job.Get(ctx, db, &map[string]any{
			"kind":       map[string]any{"_eq": RpsGameExpirySweepKind},
			"unique_key": map[string]any{"_eq": RpsGameExpirySweepKind},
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
