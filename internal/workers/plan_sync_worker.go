package workers

import (
	"context"
	"errors"
	"time"

	"github.com/tkahng/playground/internal/jobs"
)

const (
	PlanSyncSweepKind     = "plan_sync_sweep"
	PlanSyncSweepInterval = time.Hour
	// One page per run, so that other jobs get their turn.
	planSyncNextPageGap = time.Minute
	// Stripe can be slow for every team. Stop then, so that other jobs don't wait too long. The
	// teams that were left out get their turn in the next round.
	planSyncTimeout = 20 * time.Second
)

// PlanSyncJobArgs says which page of teams is next.
type PlanSyncJobArgs struct {
	Page int64
}

func (j PlanSyncJobArgs) Kind() string { return PlanSyncSweepKind }

type PlanSyncService interface {
	SyncTeamPlans(ctx context.Context, page int64) (more bool, err error)
}

type PlanSyncWorker struct {
	service  PlanSyncService
	enqueuer jobs.Enqueuer
}

func NewPlanSyncWorker(service PlanSyncService, enqueuer jobs.Enqueuer) jobs.Worker[PlanSyncJobArgs] {
	return &PlanSyncWorker{service: service, enqueuer: enqueuer}
}

func SeedPlanSyncJob(ctx context.Context, enqueuer jobs.Enqueuer) error {
	return enqueueSweep(ctx, enqueuer, &PlanSyncJobArgs{}, time.Now())
}

// Work compares one page of teams with Stripe, then schedules the next page or the next round.
func (w *PlanSyncWorker) Work(ctx context.Context, job *jobs.Job[PlanSyncJobArgs]) error {
	syncCtx, cancel := context.WithTimeout(ctx, planSyncTimeout)
	defer cancel()
	more, err := w.service.SyncTeamPlans(syncCtx, job.Args.Page)
	next, gap := PlanSyncJobArgs{}, PlanSyncSweepInterval
	if more {
		next.Page, gap = job.Args.Page+1, planSyncNextPageGap
	}
	return errors.Join(err, enqueueSweep(ctx, w.enqueuer, &next, time.Now().Add(gap)))
}
