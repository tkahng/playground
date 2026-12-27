package workers

import (
	"context"
	"time"

	"github.com/tkahng/playground/internal/jobs"
	"github.com/tkahng/playground/internal/tools/types"
)

// sweepMaxAttempts lets a sweep run again when it couldn't queue its next run, for example
// because the database was restarting. Otherwise it would stop until the app restarts.
const sweepMaxAttempts = 10

// enqueueSweep queues the next run of a job that repeats. Its kind is its unique key, so each
// sweep is queued at most once.
func enqueueSweep(ctx context.Context, enqueuer jobs.Enqueuer, args jobs.JobArgs, runAfter time.Time) error {
	// A sweep that ran out of time must still be able to queue its next run.
	return enqueuer.Enqueue(context.WithoutCancel(ctx), &jobs.EnqueueParams{
		Args:        args,
		RunAfter:    runAfter,
		MaxAttempts: sweepMaxAttempts,
		UniqueKey:   types.Pointer(args.Kind()),
	})
}
