package workers

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/jobs"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/notification"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

type sentWarning struct {
	playerID  uuid.UUID
	notifType string
	payload   any
}

type recordingWarningSender struct{ sent []sentWarning }

func (r *recordingWarningSender) Notify(_ context.Context, playerID uuid.UUID, notifType string, payload any) error {
	r.sent = append(r.sent, sentWarning{playerID, notifType, payload})
	return nil
}

func TestRpsExpiryWarningWorker_WarnsOnceAndRepeats(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewStorageAdapter(db)
		user, err := adapter.User().CreateUser(ctx, &models.User{Email: "expiry-warning@example.com"})
		require.NoError(t, err)
		player, err := adapter.Gaming().CreatePlayer(ctx, &models.Player{Email: user.Email, UserID: &user.ID})
		require.NoError(t, err)
		game, err := adapter.Gaming().CreateRpsGame(ctx, &models.RpsGame{
			Status:    models.RpsGameStatusPending,
			ExpiresAt: time.Now().Add(time.Hour),
			Metadata:  []byte("{}"),
		})
		require.NoError(t, err)
		_, err = adapter.Gaming().CreateRpsParticipant(ctx, &models.RpsParticipant{
			GameID:   game.ID,
			PlayerID: player.ID,
			Type:     models.RpsParticipantTypeHost,
			Status:   models.RpsParticipantStatusPending,
			Move:     models.RpsParticipantMoveRock,
			Result:   models.RpsParticipantResultTie,
			Metadata: []byte("{}"),
		})
		require.NoError(t, err)

		sender := &recordingWarningSender{}
		enqueuer := &mockEnqueuer{}
		worker := NewRpsExpiryWarningWorker(adapter, sender, enqueuer)
		job := &jobs.Job[RpsExpiryWarningJobArgs]{JobRow: &models.JobRow{}}
		require.NoError(t, worker.Work(ctx, job))
		require.NoError(t, worker.Work(ctx, job))

		require.Len(t, sender.sent, 1)
		assert.Equal(t, player.ID, sender.sent[0].playerID)
		assert.Equal(t, "rps_game_expiring_soon", sender.sent[0].notifType)
		payload, ok := sender.sent[0].payload.(*notification.NotificationPayload[notification.RpsGameExpiringSoonData])
		require.True(t, ok, "payload is %T", sender.sent[0].payload)
		assert.Equal(t, game.ID, payload.Data.GameID)
		assert.Len(t, enqueuer.enqueued, 2)
	})
}

func TestRpsExpiryWarningWorker_RepeatsAfterError(t *testing.T) {
	t.Parallel()
	enqueuer := &mockEnqueuer{}
	// Without a database behind it, every query returns an error.
	adapter := &stores.StorageAdapterDecorator{GamingFunc: &stores.DbGamingStoreDecorator{}}
	worker := NewRpsExpiryWarningWorker(adapter, &recordingWarningSender{}, enqueuer)

	require.Error(t, worker.Work(context.Background(), &jobs.Job[RpsExpiryWarningJobArgs]{JobRow: &models.JobRow{}}))
	assert.Len(t, enqueuer.enqueued, 1)
}
