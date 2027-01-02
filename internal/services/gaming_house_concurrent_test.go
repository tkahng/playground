package services

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

// playHouse plays a game against the house without a bet.
func playHouse(ctx context.Context, svc *DbRpsGameService, player uuid.UUID) error {
	_, err := svc.ChallengeHouse(ctx, &ChallengeHouseInput{
		RequestingPlayerID:   player,
		RequestingPlayerMove: models.RpsParticipantMoveRock,
	})
	return err
}

// A player has to wait between two games against the house. That must also hold for two requests
// sent at once: one is played, and the other gets the usual answer.
func TestChallengeHouse_TwoAtOnce_OneIsPlayed(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		// A player who hasn't played the house yet.
		adapter := stores.NewDbAdapterDecorators(db)
		svc := newHouseTestService(t, ctx, adapter)
		player := stores.MustCreatePlayer(t, ctx, adapter.Gaming())

		// The first game isn't saved yet when the second request comes in.
		second := make(chan error, 1)
		require.NoError(t, adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
			if err := playHouse(txCtx, svc, player.ID); err != nil {
				return err
			}
			go func() { second <- playHouse(ctx, svc, player.ID) }()
			testdb.WaitUntilBlocked(t, db, 1)
			return nil
		}))

		// The second request is told to wait, and only the first game is saved.
		err := <-second
		games, countErr := adapter.Gaming().CountRpsGames(ctx, &stores.RpsGameFilter{})
		require.NoError(t, countErr)
		assert.EqualValues(t, 1, games)
		assertStatus(t, http.StatusTooManyRequests, err)
	})
}

// A player with a pending game can't play the house, also when that game is still being saved.
func TestChallengeHouse_WaitsForChallenge(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		// Two players who aren't in a game.
		adapter := stores.NewDbAdapterDecorators(db)
		svc := newHouseTestService(t, ctx, adapter)
		player := stores.MustCreatePlayer(t, ctx, adapter.Gaming())
		other := stores.MustCreatePlayer(t, ctx, adapter.Gaming())

		// The player's challenge to the other one isn't saved yet when they play the house.
		played := make(chan error, 1)
		require.NoError(t, adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
			if err := challenge(txCtx, svc, player.ID, other.ID); err != nil {
				return err
			}
			go func() { played <- playHouse(ctx, svc, player.ID) }()
			testdb.WaitUntilBlocked(t, db, 1)
			return nil
		}))

		assertStatus(t, http.StatusConflict, <-played)
	})
}

// Every house game refers to the same house player. Games of different players must not wait for
// each other because of that.
func TestChallengeHouse_DoesNotWaitForTheHouse(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		// Two players, and the house.
		adapter := stores.NewDbAdapterDecorators(db)
		svc := newHouseTestService(t, ctx, adapter)
		first := stores.MustCreatePlayer(t, ctx, adapter.Gaming())
		second := stores.MustCreatePlayer(t, ctx, adapter.Gaming())

		// The first player's game isn't saved yet when the second one plays. A game that waits runs
		// into the time limit, because the first one is saved only after it.
		require.NoError(t, adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
			if err := playHouse(txCtx, svc, first.ID); err != nil {
				return err
			}
			limited, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			return playHouse(limited, svc, second.ID)
		}))
	})
}
