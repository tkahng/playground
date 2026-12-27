package services

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

// Both players must be free for a new game in either role once their game has expired.
func TestExpireGames_FreesBothPlayers(t *testing.T) {
	t.Parallel()
	bet := int64(100)
	for _, tt := range []struct {
		name string
		bet  *int64
	}{
		{name: "with a bet", bet: &bet},
		{name: "without a bet"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				adapter := stores.NewDbAdapterDecorators(db)
				ledger := NewDbLedgerService(adapter)
				service := NewDbRpsGameService(adapter, NewDbBettingService(adapter, ledger))
				newPlayer := func(email string) *models.Player {
					user := mustCreateUser(t, ctx, adapter, email)
					player, err := adapter.Gaming().CreatePlayer(ctx, &models.Player{Email: email, UserID: &user.ID})
					require.NoError(t, err)
					mustFundPlayerWallet(t, ctx, adapter, ledger, player.UserID, 1000)
					return player
				}
				host, guest := newPlayer("expiry-host@example.com"), newPlayer("expiry-guest@example.com")
				challenge := func(from, to *models.Player) *RpsGameWithParticipants {
					game, err := service.RequestGame(ctx, &RpsGameRequestInput{
						RequestingPlayerID:   from.ID,
						InvitedPlayerID:      to.ID,
						RequestingPlayerMove: models.RpsParticipantMoveRock,
						DurationSeconds:      GameDurationSeconds,
						BetAmount:            tt.bet,
						HostUserID:           from.UserID,
					})
					require.NoError(t, err)
					return game
				}

				for _, pair := range [][2]*models.Player{{host, guest}, {host, guest}, {guest, host}} {
					game := challenge(pair[0], pair[1])
					expireGameInDb(t, ctx, db, game.RpsGame.ID)

					count, err := service.ExpireGamesAndRefundBets(ctx)
					require.NoError(t, err)
					assert.Equal(t, 1, count)

					expired, err := service.FindRpsGameWithParticipants(ctx, game.RpsGame.ID)
					require.NoError(t, err)
					assert.Equal(t, models.RpsGameStatusCancelled, expired.RpsGame.Status)
					assert.Equal(t, models.RpsParticipantStatusDeclined, expired.InvitedParticipant.Status)
					assert.Equal(t, models.RpsParticipantStatusCompleted, expired.RequestingParticipant.Status)
					wallet, err := ledger.GetOrCreateUserWallet(ctx, *pair[0].UserID)
					require.NoError(t, err)
					assert.Equal(t, int64(1000), wallet.AvailableBalance())
				}
			})
		})
	}
}
