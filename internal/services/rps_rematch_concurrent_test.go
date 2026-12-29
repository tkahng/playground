package services

import (
	"bytes"
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apierrors"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

// mustRequestRematch lets the host of a completed game ask the guest for a rematch.
func mustRequestRematch(t *testing.T, ctx context.Context, svc *DbRpsGameService, game *RpsGameWithParticipants) *models.RpsRematchRequest {
	t.Helper()
	rematch, err := svc.RequestRematch(ctx, &RematchRequestInput{
		OriginalGameID:     game.RpsGame.ID,
		RequestingPlayerID: game.RequestingParticipant.PlayerID,
		InvitedPlayerID:    game.InvitedParticipant.PlayerID,
	})
	require.NoError(t, err)
	return rematch
}

// challenge starts a game without a bet.
func challenge(ctx context.Context, svc *DbRpsGameService, host, guest uuid.UUID) error {
	_, err := svc.RequestGame(ctx, &RpsGameRequestInput{
		RequestingPlayerID:   host,
		InvitedPlayerID:      guest,
		RequestingPlayerMove: models.RpsParticipantMoveRock,
		DurationSeconds:      GameDurationSeconds,
	})
	return err
}

// assertStatus checks that err is the given answer to the client, and not an internal error.
func assertStatus(t *testing.T, status int, err error) {
	t.Helper()
	var apiErr *apierrors.AppError
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, status, apiErr.GetStatus())
}

// A rematch request has one result: accepted, declined or expired. When two of these happen at
// once, the first to be saved wins, and the second must see that and change nothing.
func TestRematch_FirstResultStays(t *testing.T) {
	t.Parallel()
	const accepted, declined, expired = models.RpsRematchStatusAccepted, models.RpsRematchStatusDeclined, models.RpsRematchStatusExpired
	for _, tt := range []struct{ first, second models.RpsRematchStatus }{
		{accepted, expired},
		{declined, expired},
		{accepted, declined},
		{declined, accepted},
		{expired, accepted},
		{expired, declined},
	} {
		t.Run(string(tt.first)+" before "+string(tt.second), func(t *testing.T) {
			t.Parallel()
			testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
				// A pending request.
				adapter := stores.NewDbAdapterDecorators(db)
				svc := NewDbRpsGameService(adapter, nil)
				game := mustRematchCompletedGame(t, ctx, adapter)
				rematch := mustRequestRematch(t, ctx, svc, game)

				// moveClock puts the request before its last moment, or after it if the action is to
				// expire it. Both actions happen around that moment, so each one can see its own side.
				moveClock := func(ctx context.Context, action models.RpsRematchStatus) error {
					expiresAt := time.Now().Add(time.Hour)
					if action == expired {
						expiresAt = time.Now().Add(-time.Minute)
					}
					_, err := database.Exec(ctx, db, "UPDATE gaming.rps_rematch_requests SET expires_at = $2 WHERE id = $1", rematch.ID, expiresAt)
					return err
				}

				// act gives the request a result, and returns how many requests the expiry job changed.
				act := func(ctx context.Context, action models.RpsRematchStatus) (count int, err error) {
					switch action {
					case accepted:
						_, err = svc.AcceptRematch(ctx, &RematchAcceptInput{
							RematchID:       rematch.ID,
							InvitedPlayerID: rematch.InvitedPlayerID,
							HostMove:        models.RpsParticipantMoveRock,
						})
					case declined:
						_, err = svc.DeclineRematch(ctx, rematch.ID, rematch.InvitedPlayerID)
					case expired:
						count, err = svc.ExpireRematches(ctx)
					}
					return count, err
				}

				// The first action is done but not saved yet when the second one starts. The second has to
				// wait for it, and goes on when the transaction ends.
				type result struct {
					count int
					err   error
				}
				second := make(chan result, 1)
				require.NoError(t, moveClock(ctx, tt.second))
				require.NoError(t, adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
					if err := moveClock(txCtx, tt.first); err != nil {
						return err
					}
					if _, err := act(txCtx, tt.first); err != nil {
						return err
					}

					go func() {
						count, err := act(ctx, tt.second)
						second <- result{count, err}
					}()
					testdb.WaitUntilBlocked(t, db, 1)
					return nil
				}))

				// A player gets a clear answer. The job skips the request without an error.
				got := <-second
				if tt.second == expired {
					assert.NoError(t, got.err)
					assert.Zero(t, got.count)
				} else {
					assertStatus(t, http.StatusBadRequest, got.err)
				}

				// The first result is still there, and only an accepted request has a new game.
				stored, err := adapter.Gaming().FindRpsRematchRequest(ctx, &stores.RpsRematchFilter{Ids: []uuid.UUID{rematch.ID}})
				require.NoError(t, err)
				assert.Equal(t, tt.first, stored.Status)
				assert.Equal(t, tt.first == accepted, stored.NewGameID != nil)
				pending, err := adapter.Gaming().CountRpsGames(ctx, &stores.RpsGameFilter{Statuses: []models.RpsGameStatus{models.RpsGameStatusPending}})
				require.NoError(t, err)
				assert.Equal(t, tt.first == accepted, pending == 1)
			})
		})
	}
}

// A player has at most one pending game. Accepting a rematch follows this rule like a challenge.
func TestAcceptRematch_OnePendingGamePerPlayer(t *testing.T) {
	t.Parallel()
	for _, busy := range []string{"accepting player", "requesting player"} {
		t.Run(busy, func(t *testing.T) {
			t.Parallel()
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				// A pending rematch request.
				adapter := stores.NewDbAdapterDecorators(db)
				svc := NewDbRpsGameService(adapter, nil)
				rematch := mustRequestRematch(t, ctx, svc, mustRematchCompletedGame(t, ctx, adapter))

				// Meanwhile, one of the two challenged someone else.
				host := rematch.InvitedPlayerID
				if busy == "requesting player" {
					host = rematch.RequestingPlayerID
				}
				other := stores.MustCreatePlayer(t, ctx, adapter.Gaming())
				require.NoError(t, challenge(ctx, svc, host, other.ID))

				// The request can't be accepted now.
				accept := func() error {
					_, err := svc.AcceptRematch(ctx, &RematchAcceptInput{
						RematchID:       rematch.ID,
						InvitedPlayerID: rematch.InvitedPlayerID,
						HostMove:        models.RpsParticipantMoveRock,
					})
					return err
				}
				assertStatus(t, http.StatusConflict, accept())

				// It stays open, so it can be accepted once the other game is over.
				games, err := adapter.Gaming().FindRpsGames(ctx, &stores.RpsGameFilter{Statuses: []models.RpsGameStatus{models.RpsGameStatusPending}})
				require.NoError(t, err)
				require.Len(t, games, 1, "only the challenge")
				_, err = svc.CancelGame(ctx, games[0].ID, host)
				require.NoError(t, err)
				assert.NoError(t, accept())
			})
		})
	}
}

// The same rule holds when the challenge is being saved while the rematch is accepted.
func TestAcceptRematch_WaitsForChallenge(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		// A pending rematch request, and a third player.
		adapter := stores.NewDbAdapterDecorators(db)
		svc := NewDbRpsGameService(adapter, nil)
		rematch := mustRequestRematch(t, ctx, svc, mustRematchCompletedGame(t, ctx, adapter))
		other := stores.MustCreatePlayer(t, ctx, adapter.Gaming())

		// The requester's challenge to someone else isn't saved yet when the rematch is accepted.
		accepted := make(chan error, 1)
		require.NoError(t, adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
			if err := challenge(txCtx, svc, rematch.RequestingPlayerID, other.ID); err != nil {
				return err
			}
			go func() {
				_, err := svc.AcceptRematch(ctx, &RematchAcceptInput{
					RematchID:       rematch.ID,
					InvitedPlayerID: rematch.InvitedPlayerID,
					HostMove:        models.RpsParticipantMoveRock,
				})
				accepted <- err
			}()
			testdb.WaitUntilBlocked(t, db, 1)
			return nil
		}))

		assertStatus(t, http.StatusConflict, <-accepted)
	})
}

// Two players who challenge each other at once lock the same two rows. They must take them in the
// same order, or each waits for the other and Postgres ends one with an error.
func TestRequestGame_OppositeChallengesDontDeadlock(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		// Two players. The test needs to know whose row is locked first.
		adapter := stores.NewDbAdapterDecorators(db)
		svc := NewDbRpsGameService(adapter, nil)
		first := stores.MustCreatePlayer(t, ctx, adapter.Gaming()).ID
		last := stores.MustCreatePlayer(t, ctx, adapter.Gaming()).ID
		if bytes.Compare(first[:], last[:]) > 0 {
			first, last = last, first
		}

		// Hold the first row, so that both challenges are under way before either can finish.
		results := make(chan error, 2)
		require.NoError(t, adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
			if _, err := adapter.Gaming().FindPlayerForUpdate(txCtx, first); err != nil {
				return err
			}
			go func() { results <- challenge(ctx, svc, first, last) }()
			testdb.WaitUntilBlocked(t, db, 1)
			go func() { results <- challenge(ctx, svc, last, first) }()
			testdb.WaitUntilBlocked(t, db, 2)
			return nil
		}))

		// One challenge is made. The other gets the normal answer for a player who is busy.
		err1, err2 := <-results, <-results
		if err1 == nil {
			err1, err2 = err2, err1
		}
		assert.NoError(t, err2)
		assertStatus(t, http.StatusConflict, err1)
	})
}

// Saving a row that refers to a player, such as a rematch request, must not wait for that player's
// lock. It refers to two players in its own order, so waiting could end in a deadlock.
func TestRequestRematch_DoesNotWaitForPlayers(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		svc := NewDbRpsGameService(adapter, nil)
		game := mustRematchCompletedGame(t, ctx, adapter)

		// Another transaction locks both players. The time limit only ends the test if the request waits.
		require.NoError(t, adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
			for _, p := range []*models.RpsParticipant{game.RequestingParticipant, game.InvitedParticipant} {
				if _, err := adapter.Gaming().FindPlayerForUpdate(txCtx, p.PlayerID); err != nil {
					return err
				}
			}
			limited, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			_, err := svc.RequestRematch(limited, &RematchRequestInput{
				OriginalGameID:     game.RpsGame.ID,
				RequestingPlayerID: game.RequestingParticipant.PlayerID,
				InvitedPlayerID:    game.InvitedParticipant.PlayerID,
			})
			return err
		}))
	})
}
