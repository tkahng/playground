package workers

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/tkahng/playground/internal/jobs"
)

const (
	OldJobsSweepKind     = "old_jobs_sweep"
	OldJobsSweepInterval = time.Hour
	// A sweep deletes one batch, so that it doesn't hold up other jobs. If there is more, the
	// next one comes sooner.
	oldJobsBatchSize    = 1000
	oldJobsNextBatchGap = time.Minute
)

type OldJobsJobArgs struct{}

func (j OldJobsJobArgs) Kind() string { return OldJobsSweepKind }

// OldJobsDeleter is the part of the job manager that the worker needs.
type OldJobsDeleter interface {
	DeleteOldJobs(ctx context.Context, limit int) (int64, error)
}

type OldJobsWorker struct {
	deleter  OldJobsDeleter
	enqueuer jobs.Enqueuer
}

func NewOldJobsWorker(deleter OldJobsDeleter, enqueuer jobs.Enqueuer) jobs.Worker[OldJobsJobArgs] {
	return &OldJobsWorker{deleter: deleter, enqueuer: enqueuer}
}

func SeedOldJobsJob(ctx context.Context, enqueuer jobs.Enqueuer) error {
	return enqueueSweep(ctx, enqueuer, &OldJobsJobArgs{}, time.Now())
}

// Work deletes jobs that finished long ago, then schedules the next run.
func (w *OldJobsWorker) Work(ctx context.Context, job *jobs.Job[OldJobsJobArgs]) error {
	deleted, err := w.deleter.DeleteOldJobs(ctx, oldJobsBatchSize)
	if deleted > 0 {
		slog.InfoContext(ctx, "old jobs sweep: deleted finished jobs", slog.Int64("count", deleted))
	}
	next := OldJobsSweepInterval
	if deleted == oldJobsBatchSize {
		next = oldJobsNextBatchGap
	}
	return errors.Join(err, enqueueSweep(ctx, w.enqueuer, &OldJobsJobArgs{}, time.Now().Add(next)))
}
