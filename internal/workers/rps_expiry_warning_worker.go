package workers

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/jobs"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/notification"
	"github.com/tkahng/playground/internal/stores"
)

const (
	RpsExpiryWarningSweepKind     = "rps_expiry_warning_sweep"
	RpsExpiryWarningSweepInterval = 30 * time.Minute
	// RpsExpiryWarningWindow is how far ahead of expiry the warning is sent.
	RpsExpiryWarningWindow = 24 * time.Hour
)

type RpsExpiryWarningJobArgs struct{}

func (j RpsExpiryWarningJobArgs) Kind() string { return RpsExpiryWarningSweepKind }

// RpsExpiryWarningSender is the player notification interface the worker needs.
// services.DbPlayerNotifier satisfies this interface without importing the services package.
type RpsExpiryWarningSender interface {
	Notify(ctx context.Context, playerID uuid.UUID, notifType string, ssePayload any) error
}

type RpsExpiryWarningWorker struct {
	adapter  stores.StorageAdapterInterface
	notifier RpsExpiryWarningSender
	enqueuer jobs.Enqueuer
}

func NewRpsExpiryWarningWorker(
	adapter stores.StorageAdapterInterface,
	notifier RpsExpiryWarningSender,
	enqueuer jobs.Enqueuer,
) jobs.Worker[RpsExpiryWarningJobArgs] {
	return &RpsExpiryWarningWorker{adapter: adapter, notifier: notifier, enqueuer: enqueuer}
}

func SeedRpsExpiryWarningJob(ctx context.Context, enqueuer jobs.Enqueuer) error {
	return enqueueSweep(ctx, enqueuer, &RpsExpiryWarningJobArgs{}, time.Now())
}

func (w *RpsExpiryWarningWorker) Work(ctx context.Context, job *jobs.Job[RpsExpiryWarningJobArgs]) error {
	games, err := w.adapter.Gaming().FindPendingGamesExpiringWithin(ctx, RpsExpiryWarningWindow)
	for _, game := range games {
		w.sendWarningForGame(ctx, game)
		if err := w.adapter.Gaming().MarkRpsGameExpirySent(ctx, game); err != nil {
			slog.WarnContext(ctx, "rps expiry warning: failed to mark game as warned",
				slog.String("game_id", game.ID.String()), slog.Any("error", err))
		}
	}

	if len(games) > 0 {
		slog.InfoContext(ctx, "rps expiry warning: sent warnings", slog.Int("count", len(games)))
	}

	return errors.Join(err, enqueueSweep(ctx, w.enqueuer, &RpsExpiryWarningJobArgs{}, time.Now().Add(RpsExpiryWarningSweepInterval)))
}

func (w *RpsExpiryWarningWorker) sendWarningForGame(ctx context.Context, game *models.RpsGame) {
	participants, err := w.adapter.Gaming().FindRpsParticipants(ctx, &stores.RpsParticipantFilter{
		RpsGameIds: []uuid.UUID{game.ID},
	})
	if err != nil {
		slog.WarnContext(ctx, "rps expiry warning: failed to load participants",
			slog.String("game_id", game.ID.String()), slog.Any("error", err))
		return
	}
	payload := notification.NewNotificationPayload(
		"Game expiring soon",
		"A pending game expires within a day",
		notification.RpsGameExpiringSoonData{
			GameID:    game.ID,
			ExpiresAt: game.ExpiresAt.Format(time.RFC3339),
		},
	)
	for _, p := range participants {
		if err := w.notifier.Notify(ctx, p.PlayerID, payload.Data.Kind(), payload); err != nil {
			slog.WarnContext(ctx, "rps expiry warning: notify failed",
				slog.String("player_id", p.PlayerID.String()), slog.Any("error", err))
		}
	}
}
