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

// recordingWarningSender keeps the warnings instead of sending them.
type recordingWarningSender struct{ sent []sentWarning }

func (r *recordingWarningSender) Notify(_ context.Context, playerID uuid.UUID, notifType string, payload any) error {
	r.sent = append(r.sent, sentWarning{playerID, notifType, payload})
	return nil
}

// A player gets one warning for a game that is about to expire, however often the job runs. The
// job must also queue its next run each time, or warnings stop.
func TestRpsExpiryWarningWorker_WarnsOnceAndRepeats(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewStorageAdapter(db)

		// A player with a user account.
		user, err := adapter.User().CreateUser(ctx, &models.User{Email: "expiry-warning@example.com"})
		require.NoError(t, err)
		player, err := adapter.Gaming().CreatePlayer(ctx, &models.Player{Email: user.Email, UserID: &user.ID})
		require.NoError(t, err)

		// A pending game that expires in an hour. Warnings go out a day ahead, so it is due.
		game, err := adapter.Gaming().CreateRpsGame(ctx, &models.RpsGame{
			Status:    models.RpsGameStatusPending,
			ExpiresAt: time.Now().Add(time.Hour),
			Metadata:  []byte("{}"),
		})
		require.NoError(t, err)

		// The player takes part in the game, so the warning goes to them.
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

		// Set up the job. It records what it sends and queues.
		sender := &recordingWarningSender{}
		enqueuer := &mockEnqueuer{}
		worker := NewRpsExpiryWarningWorker(adapter, sender, enqueuer)
		job := &jobs.Job[RpsExpiryWarningJobArgs]{JobRow: &models.JobRow{}}

		// Run the job twice. The first run marks the game as warned, so the second must send nothing.
		require.NoError(t, worker.Work(ctx, job))
		require.NoError(t, worker.Work(ctx, job))

		// One warning, to the right player and about the right game.
		require.Len(t, sender.sent, 1)
		assert.Equal(t, player.ID, sender.sent[0].playerID)
		// The UI listens for this name.
		assert.Equal(t, "rps_game_expiring_soon", sender.sent[0].notifType)
		// The live stream finds an event's name by its Go type, so the type matters too.
		payload, ok := sender.sent[0].payload.(*notification.NotificationPayload[notification.RpsGameExpiringSoonData])
		require.True(t, ok, "payload is %T", sender.sent[0].payload)
		assert.Equal(t, game.ID, payload.Data.GameID)

		// Both runs queued the next one, including the run that had nothing to send.
		assert.Len(t, enqueuer.enqueued, 2)
	})
}

// One failed run must not stop the later ones.
func TestRpsExpiryWarningWorker_RepeatsAfterError(t *testing.T) {
	t.Parallel()
	enqueuer := &mockEnqueuer{}
	// Without a database behind it, every query returns an error.
	adapter := &stores.StorageAdapterDecorator{GamingFunc: &stores.DbGamingStoreDecorator{}}
	worker := NewRpsExpiryWarningWorker(adapter, &recordingWarningSender{}, enqueuer)

	// The error is returned, so the poller knows that the run failed, and the next run is queued.
	require.Error(t, worker.Work(context.Background(), &jobs.Job[RpsExpiryWarningJobArgs]{JobRow: &models.JobRow{}}))
	assert.Len(t, enqueuer.enqueued, 1)
}
