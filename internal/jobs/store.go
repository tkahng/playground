package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
)

type EnqueueParams struct {
	Args        JobArgs   // Job arguments (must implement JobArgs interface)
	UniqueKey   *string   // Optional unique key for deduplication
	RunAfter    time.Time // When the job should become available for processing
	MaxAttempts int       // Maximum number of attempts before marking as failed
}
type Enqueuer interface {
	// Enqueue adds a single job to the queue and returns its time-ordered UUIDv7
	Enqueue(ctx context.Context, args *EnqueueParams) error

	// EnqueueMany efficiently adds multiple jobs in batches using transactions
	// Processes jobs in chunks to prevent overwhelming the database
	EnqueueMany(ctx context.Context, jobs ...*EnqueueParams) error
}

const maxBatchSize = 1000

// stuckAfter is well above the poller's 30 second limit per job, so running jobs are left alone.
const stuckAfter = 5 * time.Minute

// Finished jobs are kept for a while, to see what happened. Failed ones are kept longer, so that
// there is time to look into them.
const (
	keepDoneJobs   = 7 * 24 * time.Hour
	keepFailedJobs = 30 * 24 * time.Hour
)

type JobStore interface {
	SaveJob(ctx context.Context, args *EnqueueParams) error
	SaveManyJobs(ctx context.Context, jobs ...*EnqueueParams) error
	ClaimPendingJobs(ctx context.Context, limit int) ([]*models.JobRow, error)
	ReleaseStuckJobs(ctx context.Context) error
	MarkDone(ctx context.Context, id uuid.UUID) error
	MarkFailed(ctx context.Context, id uuid.UUID, reason string) error
	RescheduleJob(ctx context.Context, id uuid.UUID, delay time.Duration) error
	DeleteOldJobs(ctx context.Context, limit int) (int64, error)
	RunInTx(ctx context.Context, fn func(JobStore) error) error
}
type DbJobStore struct {
	db database.Dbx
}

const query string = `--sql
		INSERT INTO app.jobs (id, kind, unique_key, payload, status, run_after, attempts, max_attempts, created_at, updated_at)
		VALUES ($1, $2, $3, $4, 'pending', $5, 0, $6, clock_timestamp(), clock_timestamp())
		ON CONFLICT (unique_key)
		WHERE status IN ('pending', 'processing')
		DO UPDATE SET
			payload = EXCLUDED.payload,
			status = EXCLUDED.status,
			run_after = EXCLUDED.run_after,
			attempts = EXCLUDED.attempts,
			max_attempts = EXCLUDED.max_attempts,
			created_at = EXCLUDED.created_at,
			updated_at = clock_timestamp()
	`

// SaveJob implements JobStore.
func (s *DbJobStore) SaveJob(ctx context.Context, job *EnqueueParams) error {
	db := database.GetContextOrDefaultDbx(ctx, s.db)
	payload, err := json.Marshal(job.Args)
	if err != nil {
		return fmt.Errorf("marshal args: %w", err)
	}

	// Generate time-ordered UUIDv7 for better database performance
	id, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("generate uuid: %w", err)
	}

	_, err = db.Exec(ctx, query, id, job.Args.Kind(), job.UniqueKey, payload, job.RunAfter, job.MaxAttempts)

	return err
}

// SaveManyJobs implements JobStore.
func (e *DbJobStore) SaveManyJobs(ctx context.Context, jobs ...*EnqueueParams) error {
	if len(jobs) == 0 {
		return nil
	}

	// Process in chunks to prevent overwhelming the database
	for i := 0; i < len(jobs); i += maxBatchSize {
		end := min(i+maxBatchSize, len(jobs))

		if err := e.processBatch(ctx, jobs[i:end]); err != nil {
			return fmt.Errorf("batch %d-%d: %w", i, end, err)
		}
	}

	return nil
}
func (e *DbJobStore) processBatch(ctx context.Context, jobs []*EnqueueParams) error {
	db := database.GetContextOrDefaultDbx(ctx, e.db)
	tx, err := db.BeginTx(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	batch := &pgx.Batch{}

	// Prepare all insert statements for this batch
	for _, job := range jobs {
		if err := e.addJobToBatch(batch, job); err != nil {
			return err
		}
	}

	// Execute the batch and check for errors
	if err := e.executeBatch(ctx, tx, batch, len(jobs)); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// addJobToBatch adds a single job to the batch operation
func (e *DbJobStore) addJobToBatch(batch *pgx.Batch, job *EnqueueParams) error {
	if job == nil {
		return errors.New("job is nil")
	}
	payload, err := json.Marshal(job.Args)
	if err != nil {
		return fmt.Errorf("marshal args: %w", err)
	}

	id, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("generate uuid: %w", err)
	}

	batch.Queue(query, id, job.Args.Kind(), job.UniqueKey, payload, job.RunAfter, job.MaxAttempts)

	return nil
}

// executeBatch sends the batch to the database and verifies all operations succeeded
func (e *DbJobStore) executeBatch(ctx context.Context, tx pgx.Tx, batch *pgx.Batch, expectedResults int) error {
	br := tx.SendBatch(ctx, batch)
	defer br.Close()

	// Verify all operations completed successfully
	for i := range expectedResults {
		_, err := br.Exec()
		if err != nil {
			return fmt.Errorf("job %d in batch: %w", i, err)
		}
	}

	return nil
}

var _ JobStore = (*DbJobStore)(nil)

func (s *DbJobStore) RunInTx(ctx context.Context, fn func(JobStore) error) error {
	db := database.GetContextOrDefaultDbx(ctx, s.db)
	tx, err := db.BeginTx(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	err = fn(&DbJobStore{db: database.NewTxQueries(tx)})
	if err == nil {
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit transaction: %w", err)
		}
	}
	return err
}

func NewDbJobStore(db database.Dbx) *DbJobStore {
	return &DbJobStore{
		db: db,
	}
}

func (s *DbJobStore) ClaimPendingJobs(ctx context.Context, limit int) ([]*models.JobRow, error) {
	db := database.GetContextOrDefaultDbx(ctx, s.db)
	rows, err := db.Query(ctx, `
		UPDATE app.jobs SET status='processing', updated_at=clock_timestamp(), attempts=attempts+1
		WHERE id IN (
			SELECT id FROM app.jobs
			WHERE status='pending' AND run_after <= clock_timestamp() + interval '200ms' AND attempts < max_attempts
			ORDER BY run_after
			LIMIT $1
			FOR UPDATE SKIP LOCKED
		)
		RETURNING id, kind, unique_key, payload, status, run_after, attempts, max_attempts, last_error, created_at, updated_at
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var jobs []*models.JobRow
	for rows.Next() {
		var row models.JobRow
		if err := rows.Scan(
			&row.ID, &row.Kind, &row.UniqueKey, &row.Payload, &row.Status, &row.RunAfter,
			&row.Attempts, &row.MaxAttempts, &row.LastError, &row.CreatedAt, &row.UpdatedAt,
		); err != nil {
			return nil, err
		}
		jobs = append(jobs, &row)
	}
	return jobs, rows.Err()
}

// ReleaseStuckJobs puts jobs back in the queue when the app stopped while running them. A
// job with no attempts left fails instead, so one that crashes the app can't loop forever.
func (s *DbJobStore) ReleaseStuckJobs(ctx context.Context) error {
	released, err := database.Exec(ctx, s.db, `
		UPDATE app.jobs SET
			status = CASE WHEN attempts >= max_attempts THEN 'failed' ELSE 'pending' END::app.job_status,
			last_error = 'interrupted while running',
			updated_at = clock_timestamp()
		WHERE status = 'processing' AND updated_at < clock_timestamp() - $1::interval
	`, stuckAfter)
	if err != nil {
		return err
	}
	if released > 0 {
		slog.WarnContext(ctx, "released stuck jobs", slog.Int64("count", released))
	}
	return nil
}

// MarkDone and RescheduleJob only change a job that is still processing. One that was queued
// again under its unique key while it ran is pending, and must run again.
func (s *DbJobStore) MarkDone(ctx context.Context, id uuid.UUID) error {
	db := database.GetContextOrDefaultDbx(ctx, s.db)
	_, err := db.Exec(ctx, `
		UPDATE app.jobs SET status='done', updated_at=clock_timestamp()
		WHERE id=$1 AND status='processing'
	`, id)
	return err
}

func (s *DbJobStore) MarkFailed(ctx context.Context, id uuid.UUID, reason string) error {
	db := database.GetContextOrDefaultDbx(ctx, s.db)
	_, err := db.Exec(ctx, `
		UPDATE app.jobs SET status='failed', last_error=$2, updated_at=clock_timestamp()
		WHERE id=$1 AND attempts >= max_attempts
	`, id, reason)
	return err
}

func (s *DbJobStore) RescheduleJob(ctx context.Context, id uuid.UUID, delay time.Duration) error {
	db := database.GetContextOrDefaultDbx(ctx, s.db)
	_, err := db.Exec(ctx, `
		UPDATE app.jobs SET run_after = clock_timestamp() + $2, updated_at = clock_timestamp(), status = 'pending'
		WHERE id = $1 AND status = 'processing'
	`, id, delay)
	return err
}

// DeleteOldJobs deletes at most limit jobs that finished long enough ago, and returns how many.
// A finished job doesn't change any more, so updated_at is when it finished.
func (s *DbJobStore) DeleteOldJobs(ctx context.Context, limit int) (int64, error) {
	return database.Exec(ctx, s.db, `
		DELETE FROM app.jobs WHERE id IN (
			SELECT id FROM app.jobs
			WHERE (status = 'done' AND updated_at < clock_timestamp() - $1::interval)
				OR (status = 'failed' AND updated_at < clock_timestamp() - $2::interval)
			LIMIT $3
			FOR UPDATE SKIP LOCKED
		)
	`, keepDoneJobs, keepFailedJobs, limit)
}

func strPtr(s string) *string { return &s }
