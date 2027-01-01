package apis_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/core"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/notification"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/sse"
)

// playerMessage is what one player was told: the event their page listens for, and its text.
type playerMessage struct{ Event, Body string }

// messagesTo returns everything a player was told. Each message is saved when it is sent.
func messagesTo(t *testing.T, ctx context.Context, app *core.BaseApp, player *models.Player) []playerMessage {
	t.Helper()
	rows, err := app.Adapter().Notification().FindNotifications(ctx, &stores.NotificationFilter{
		Channels: []string{sse.PlayerChannel(player.ID.String())},
	})
	require.NoError(t, err)
	messages := make([]playerMessage, 0, len(rows))
	for _, row := range rows {
		var payload struct {
			Notification notification.NotificationContent `json:"notification"`
		}
		require.NoError(t, json.Unmarshal(row.Payload, &payload))
		messages = append(messages, playerMessage{row.Type, payload.Notification.Body})
	}
	return messages
}

// What each player is told when the guest declines. The event is the one that makes an open page
// load the game and the points again.
var (
	hostToldDeclined  = []playerMessage{{"rps_game_cancelled", "Your Rock Paper Scissors challenge was declined"}}
	guestToldDeclined = []playerMessage{{"rps_game_cancelled", "You declined the Rock Paper Scissors challenge"}}
	toldResultIsReady = []playerMessage{{"rps_game_completed", "Your Rock Paper Scissors result is ready"}}
)

// A declined game has no result, so nobody may be told that one is ready. The host must learn that
// the guest declined, and gets the points of the bet back.
func Test_SubmitMove_DeclineTellsBothPlayers(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		app := testApi.App
		host := core.MustCreatePlayerWithOptions(t, app, core.WithPlayerRegistered(true))
		guest := core.MustCreatePlayerWithOptions(t, app, core.WithPlayerRegistered(true))

		// The host has 500 points and bets 100 of them.
		ledger := services.NewDbLedgerService(app.Adapter())
		require.NoError(t, ledger.CreditPointsPurchase(ctx, services.PointsPurchaseInput{
			UserID: *host.UserID, PointsAmount: 500, StripeSessionID: "cs_declined_bet",
		}))
		bet := int64(100)
		game, err := app.RpsGame().RequestGame(ctx, &services.RpsGameRequestInput{
			RequestingPlayerID:   host.ID,
			InvitedPlayerID:      guest.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      services.GameDurationSeconds,
			BetAmount:            &bet,
			HostUserID:           host.UserID,
		})
		require.NoError(t, err)

		// The guest declines. The route requires a move, which is ignored.
		res := testApi.TestApi.Post("/games/rps/"+game.RpsGame.ID.String()+"/submit-move",
			core.CreateTokenHeader(t, app, guest.Email),
			&apis.SubmitMoveToGameInput{Move: apis.RpsParticipantMovePaper, Status: apis.RpsGameStatusCancelled})
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())

		assert.Equal(t, hostToldDeclined, messagesTo(t, ctx, app, host))
		assert.Equal(t, guestToldDeclined, messagesTo(t, ctx, app, guest))

		// The points that the pages load again are back.
		available, err := ledger.GetUserAvailableBalance(ctx, *host.UserID)
		require.NoError(t, err)
		assert.Equal(t, int64(500), available)
	})
}

// A guest can also decline with the link from the invitation email, without signing in. The
// messages must be the same.
func Test_SubmitMoveWithToken_DeclineTellsBothPlayers(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		app := testApi.App
		host := core.MustCreatePlayerWithOptions(t, app, core.WithPlayerRegistered(true))
		guest := core.MustCreatePlayerWithOptions(t, app, core.WithPlayerRegistered(false))

		// The host invites the guest by email, and the job sends the link.
		_, err := apis.SendRpsGameRequestToUnregisteredPlayer(app, ctx, apis.UnregisteredPlayerInput{
			InvitingPlayerEmail: guest.Email,
			Move:                apis.RpsParticipantMovePaper,
		}, host)
		require.NoError(t, err)
		require.NoError(t, app.JobManager().PollOnce(ctx))

		// The guest declines with the token from that link.
		res := testApi.TestApi.Post("/games/rps/token/submit-move", &apis.SubmitMoveWithTokenInput{
			Token:  ExtractFistMessageTokenFromMailer(t, app),
			Move:   apis.RpsParticipantMoveScissors,
			Status: apis.RpsGameStatusCancelled,
		})
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())

		assert.Equal(t, hostToldDeclined, messagesTo(t, ctx, app, host))
		assert.Equal(t, guestToldDeclined, messagesTo(t, ctx, app, guest))
	})
}

// A game that was played does have a result, and both players must still be told.
func Test_SubmitMove_PlayedGameTellsBothPlayersTheResultIsReady(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		app := testApi.App
		host := core.MustCreatePlayerWithOptions(t, app, core.WithPlayerRegistered(true))
		guest := core.MustCreatePlayerWithOptions(t, app, core.WithPlayerRegistered(true))
		game := core.MustCreateGame(t, app, host.ID, guest.ID, models.RpsParticipantMoveRock)

		// The guest answers with a move.
		res := testApi.TestApi.Post("/games/rps/"+game.RpsGame.ID.String()+"/submit-move",
			core.CreateTokenHeader(t, app, guest.Email),
			&apis.SubmitMoveToGameInput{Move: apis.RpsParticipantMovePaper, Status: apis.RpsGameStatusCompleted})
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())

		assert.Equal(t, toldResultIsReady, messagesTo(t, ctx, app, host))
		assert.Equal(t, toldResultIsReady, messagesTo(t, ctx, app, guest))
	})
}

// A host who cancels sends the same event as a guest who declines. Nobody declined, so the text must
// say that the challenge was retracted, and the host isn't told about their own action.
func Test_CancelGame_TellsGuestItWasRetracted(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		app := testApi.App
		host := core.MustCreatePlayerWithOptions(t, app, core.WithPlayerRegistered(true))
		guest := core.MustCreatePlayerWithOptions(t, app, core.WithPlayerRegistered(true))
		game := core.MustCreateGame(t, app, host.ID, guest.ID, models.RpsParticipantMoveRock)

		// The host takes the challenge back.
		res := testApi.TestApi.Post("/games/rps/"+game.RpsGame.ID.String()+"/cancel",
			core.CreateTokenHeader(t, app, host.Email))
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())

		assert.Empty(t, messagesTo(t, ctx, app, host))
		assert.Equal(t, []playerMessage{{"rps_game_cancelled", "The challenge was retracted"}}, messagesTo(t, ctx, app, guest))
	})
}
