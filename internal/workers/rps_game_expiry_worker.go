package workers

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/tkahng/playground/internal/jobs"
)

const RpsGameExpirySweepKind = "rps_game_expiry_sweep"
const RpsGameExpirySweepInterval = time.Minute

type RpsGameExpiryJobArgs struct{}

func (j RpsGameExpiryJobArgs) Kind() string {
	return RpsGameExpirySweepKind
}

// RpsGameExpiryServiceInterface is the subset of RpsGameService needed by the expiry workers.
type RpsGameExpiryServiceInterface interface {
	ExpireGamesAndRefundBets(ctx context.Context) (int, error)
	ExpireRematches(ctx context.Context) (int, error)
}

type RpsGameExpiryWorker struct {
	rpsGame  RpsGameExpiryServiceInterface
	enqueuer jobs.Enqueuer
}

func NewRpsGameExpiryWorker(rpsGame RpsGameExpiryServiceInterface, enqueuer jobs.Enqueuer) jobs.Worker[RpsGameExpiryJobArgs] {
	return &RpsGameExpiryWorker{rpsGame: rpsGame, enqueuer: enqueuer}
}

// SeedRpsGameExpiryJob enqueues the first sweep job. Idempotent — the unique_key
// prevents a duplicate if a pending or processing job already exists.
func SeedRpsGameExpiryJob(ctx context.Context, enqueuer jobs.Enqueuer) error {
	return enqueueSweep(ctx, enqueuer, &RpsGameExpiryJobArgs{}, time.Now())
}

// Work voids pending escrow for any expired bet games, then schedules the next run.
func (w *RpsGameExpiryWorker) Work(ctx context.Context, job *jobs.Job[RpsGameExpiryJobArgs]) error {
	processed, err := w.rpsGame.ExpireGamesAndRefundBets(ctx)
	if processed > 0 {
		slog.InfoContext(ctx, "rps expiry sweep: refunded expired bet games", slog.Int("count", processed))
	}

	return errors.Join(err, enqueueSweep(ctx, w.enqueuer, &RpsGameExpiryJobArgs{}, time.Now().Add(RpsGameExpirySweepInterval)))
}
