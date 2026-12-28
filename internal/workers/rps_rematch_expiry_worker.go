package workers

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/tkahng/playground/internal/jobs"
)

const RpsRematchExpirySweepKind = "rps_rematch_expiry_sweep"
const RpsRematchExpirySweepInterval = 30 * time.Second

type RpsRematchExpiryJobArgs struct{}

func (j RpsRematchExpiryJobArgs) Kind() string {
	return RpsRematchExpirySweepKind
}

type RpsRematchExpiryWorker struct {
	svc      RpsGameExpiryServiceInterface
	enqueuer jobs.Enqueuer
}

func NewRpsRematchExpiryWorker(svc RpsGameExpiryServiceInterface, enqueuer jobs.Enqueuer) jobs.Worker[RpsRematchExpiryJobArgs] {
	return &RpsRematchExpiryWorker{svc: svc, enqueuer: enqueuer}
}

func SeedRpsRematchExpiryJob(ctx context.Context, enqueuer jobs.Enqueuer) error {
	return enqueueSweep(ctx, enqueuer, &RpsRematchExpiryJobArgs{}, time.Now())
}

func (w *RpsRematchExpiryWorker) Work(ctx context.Context, job *jobs.Job[RpsRematchExpiryJobArgs]) error {
	count, err := w.svc.ExpireRematches(ctx)
	if count > 0 {
		slog.InfoContext(ctx, "rps rematch expiry sweep: expired pending rematches", slog.Int("count", count))
	}
	return errors.Join(err, enqueueSweep(ctx, w.enqueuer, &RpsRematchExpiryJobArgs{}, time.Now().Add(RpsRematchExpirySweepInterval)))
}
