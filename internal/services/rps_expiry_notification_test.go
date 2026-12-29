package services

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/notification"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

type sentToPlayer struct {
	playerID uuid.UUID
	kind     string
	payload  any
}

// recordingPlayerNotifier keeps what is sent, instead of sending it.
type recordingPlayerNotifier struct {
	sent []sentToPlayer
	// onNotify runs for each message. Its error is the result of sending.
	onNotify func(playerID uuid.UUID) error
}

func (r *recordingPlayerNotifier) Notify(_ context.Context, playerID uuid.UUID, kind string, payload any) error {
	r.sent = append(r.sent, sentToPlayer{playerID, kind, payload})
	if r.onNotify != nil {
		return r.onNotify(playerID)
	}
	return nil
}

func (r *recordingPlayerNotifier) recipients() []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(r.sent))
	for _, s := range r.sent {
		ids = append(ids, s.playerID)
	}
	return ids
}

// Both players hear that their game expired, so that their open pages show it and the host sees the
// returned points. They hear it only once it is saved, because the pages load the game right away.
func TestExpireGames_TellsBothPlayers(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		notifier := &recordingPlayerNotifier{}
		svc := NewDbRpsGameService(adapter, nil).WithPlayerNotifier(notifier)

		// Two expired games with different players, and one that is still open.
		newGame := func() *RpsGameWithParticipants {
			game, err := svc.RequestGame(ctx, &RpsGameRequestInput{
				RequestingPlayerID:   stores.MustCreatePlayer(t, ctx, adapter.Gaming()).ID,
				InvitedPlayerID:      stores.MustCreatePlayer(t, ctx, adapter.Gaming()).ID,
				RequestingPlayerMove: models.RpsParticipantMoveRock,
				DurationSeconds:      GameDurationSeconds,
			})
			require.NoError(t, err)
			return game
		}
		first, second := newGame(), newGame()
		newGame()
		expireGameInDb(t, ctx, db, first.RpsGame.ID)
		expireGameInDb(t, ctx, db, second.RpsGame.ID)

		// Every message fails to send. While it is sent, look at the player's game through another
		// connection, which sees only what is saved.
		notifier.onNotify = func(playerID uuid.UUID) error {
			games, err := adapter.Gaming().FindRpsGames(ctx, &stores.RpsGameFilter{ParticipantIds: []uuid.UUID{playerID}})
			if assert.NoError(t, err) && assert.Len(t, games, 1) {
				assert.Equal(t, models.RpsGameStatusCancelled, games[0].Status)
			}
			return errors.New("can't send")
		}
		count, err := svc.ExpireGamesAndRefundBets(ctx)

		// The failed messages changed nothing: both games expired, and all four players were tried.
		require.NoError(t, err)
		assert.Equal(t, 2, count)
		assert.ElementsMatch(t, []uuid.UUID{
			first.RequestingParticipant.PlayerID, first.InvitedParticipant.PlayerID,
			second.RequestingParticipant.PlayerID, second.InvitedParticipant.PlayerID,
		}, notifier.recipients())
		for _, s := range notifier.sent {
			assert.Equal(t, "rps_game_expired", s.kind)
			// The live stream finds an event's name by its Go type, so the type matters too.
			assert.IsType(t, &notification.NotificationPayload[notification.RpsGameExpiredData]{}, s.payload)
		}

		// The next run has nothing to expire, so nobody hears about it again.
		_, err = svc.ExpireGamesAndRefundBets(ctx)
		require.NoError(t, err)
		assert.Len(t, notifier.sent, 4)
	})
}

// Players must not hear about an expiry that didn't happen.
func TestExpireGames_SilentWhenNotSaved(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		// A game that is over its time.
		adapter := stores.NewDbAdapterDecorators(db)
		notifier := &recordingPlayerNotifier{}
		svc := NewDbRpsGameService(adapter, nil).WithPlayerNotifier(notifier)
		game, err := svc.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   stores.MustCreatePlayer(t, ctx, adapter.Gaming()).ID,
			InvitedPlayerID:      stores.MustCreatePlayer(t, ctx, adapter.Gaming()).ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      GameDurationSeconds,
		})
		require.NoError(t, err)
		expireGameInDb(t, ctx, db, game.RpsGame.ID)

		// The job finds the pending game, but the host cancels it before the job locks it.
		gaming := stores.NewDbGamingStoreDecorator(db)
		gaming.FindExpiredPendingGamesFunc = func(ctx context.Context) ([]*models.RpsGame, error) {
			games, err := gaming.Delegate.FindExpiredPendingGames(ctx)
			require.Len(t, games, 1)
			_, cancelErr := svc.CancelGame(ctx, game.RpsGame.ID, game.RequestingParticipant.PlayerID)
			require.NoError(t, cancelErr)
			return games, err
		}
		adapter.GamingFunc = gaming
		count, err := svc.ExpireGamesAndRefundBets(ctx)

		require.NoError(t, err)
		assert.Zero(t, count)
		assert.Empty(t, notifier.sent)
	})
}

// Both players hear that a rematch request expired, whether the job finds it or the invited player
// answers too late. They hear it once.
func TestExpireRematch_TellsBothPlayers(t *testing.T) {
	t.Parallel()
	for _, by := range []string{"job", "late answer"} {
		t.Run(by, func(t *testing.T) {
			t.Parallel()
			testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
				// A request that is over its time.
				adapter := stores.NewDbAdapterDecorators(db)
				notifier := &recordingPlayerNotifier{}
				svc := NewDbRpsGameService(adapter, nil).WithPlayerNotifier(notifier)
				rematch := mustRequestRematch(t, ctx, svc, mustRematchCompletedGame(t, ctx, adapter))
				expireRowInDb(t, ctx, db, "gaming.rps_rematch_requests", rematch.ID)

				// Every message fails to send. The request must already be saved as expired by then.
				notifier.onNotify = func(uuid.UUID) error {
					stored, err := adapter.Gaming().FindRpsRematchRequest(ctx, &stores.RpsRematchFilter{Ids: []uuid.UUID{rematch.ID}})
					if assert.NoError(t, err) {
						assert.Equal(t, models.RpsRematchStatusExpired, stored.Status)
					}
					return errors.New("can't send")
				}
				if by == "late answer" {
					_, err := svc.AcceptRematch(ctx, &RematchAcceptInput{
						RematchID:       rematch.ID,
						InvitedPlayerID: rematch.InvitedPlayerID,
						HostMove:        models.RpsParticipantMoveRock,
					})
					assertStatus(t, 410, err)
				}

				// The job runs in both cases. After a late answer there is nothing left to expire.
				_, err := svc.ExpireRematches(ctx)
				require.NoError(t, err)

				assert.ElementsMatch(t, []uuid.UUID{rematch.RequestingPlayerID, rematch.InvitedPlayerID}, notifier.recipients())
				for _, s := range notifier.sent {
					assert.Equal(t, "rps_rematch_expired", s.kind)
					assert.IsType(t, &notification.NotificationPayload[notification.RpsRematchExpiredData]{}, s.payload)
				}
			})
		})
	}
}
