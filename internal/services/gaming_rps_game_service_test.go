package services

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
)

// expireGameInDb sets a game's expiry a few seconds in the past, according to
// the database clock. Tests that need an already-expired game use this instead
// of a non-positive DurationSeconds, because a game expiring "now" by the app
// clock is not yet expired when the database clock is slightly behind (TRK-161).
func expireGameInDb(t *testing.T, ctx context.Context, db database.Dbx, gameID uuid.UUID) {
	t.Helper()
	expireRowInDb(t, ctx, db, "gaming.rps_games", gameID)
}

// expireRowInDb backdates expires_at on a gaming table row by the database
// clock, so the expiry does not depend on the app and database clocks agreeing.
func expireRowInDb(t *testing.T, ctx context.Context, db database.Dbx, table string, id uuid.UUID) {
	t.Helper()
	tag, err := db.Exec(ctx,
		"UPDATE "+table+" SET expires_at = clock_timestamp() - interval '5 seconds' WHERE id = $1",
		id,
	)
	if err != nil {
		t.Fatalf("expireRowInDb(%s): %v", table, err)
	}
	if tag.RowsAffected() != 1 {
		t.Fatalf("expireRowInDb(%s): updated %d rows, want 1", table, tag.RowsAffected())
	}
}

func TestDbRpsGameService_RequestGame_Success(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		betting := NewDbBettingService(adapter, ledger)
		rpsService := NewDbRpsGameService(adapter, betting)
		player1 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("player1@gmail.com"))
		player2 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("player2@gmail.com"))
		requestInput := &RpsGameRequestInput{
			RequestingPlayerID:   player1.ID,
			InvitedPlayerID:      player2.ID,
			RequestingPlayerMove: models.RpsParticipantMovePaper,
			DurationSeconds:      60 * 60 * 24 * 7,
		}
		game, err := rpsService.RequestGame(ctx, requestInput)
		if err != nil {
			t.Fatalf("RequestGame() error = %v", err)
		}
		if game.RpsGame.CompletedAt != nil {
			t.Errorf("Expected game.CompletedAt to be nil, got %v", game.RpsGame.CompletedAt)
		}
		// if game.ExpiresAt !=
		if game.RequestingParticipant.PlayerID != player1.ID {
			t.Errorf("Expected game.RequestingParticipant.PlayerID to be %s, got %s", player1.ID, game.RequestingParticipant.PlayerID)
		}
		if game.RequestingParticipant.Move != models.RpsParticipantMovePaper {
			t.Errorf("Expected game.RequestingParticipant.Move to be %s, got %s", models.RpsParticipantMovePaper, game.RequestingParticipant.Move)
		}
		if game.InvitedParticipant.PlayerID != player2.ID {
			t.Errorf("Expected game.InvitedParticipant.PlayerID to be %s, got %s", player2.ID, game.InvitedParticipant.PlayerID)
		}
		if game.RpsGame.Status != models.RpsGameStatusPending {
			t.Errorf("Expected game.RpsGame.Status to be %s, got %s", models.RpsGameStatusPending, game.RpsGame.Status)
		}
	})
}

func TestDbRpsGameService_RespondToGameRequest_Success_InvitedPlayer_Win(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		betting := NewDbBettingService(adapter, ledger)
		rpsService := NewDbRpsGameService(adapter, betting)

		player1 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("player1@gmail.com"))
		player2 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("player2@gmail.com"))
		requestInput := &RpsGameRequestInput{
			RequestingPlayerID:   player1.ID,
			InvitedPlayerID:      player2.ID,
			RequestingPlayerMove: models.RpsParticipantMovePaper,
			DurationSeconds:      60 * 60 * 24 * 7,
		}
		game, err := rpsService.RequestGame(ctx, requestInput)
		if err != nil {
			t.Fatalf("RequestGame() error = %v", err)
		}

		respondInput := &GameRequestResponse{
			InvitedPlayerID: player2.ID,
			GameID:          game.RpsGame.ID,
			Status:          models.RpsGameStatusCompleted,
			Move:            models.RpsParticipantMoveScissors,
		}
		respondedGame, err := rpsService.RespondToGameRequest(ctx, respondInput)
		if err != nil {
			t.Fatalf("RespondToGameRequest() error = %v", err)
		}
		if respondedGame.RpsGame.ID != game.RpsGame.ID {
			t.Errorf("Expected respondedgame.RpsGame.ID to be %s, got %s", game.RpsGame.ID, respondedGame.RpsGame.ID)
		}
		if respondedGame.RpsGame.Status != models.RpsGameStatusCompleted {
			t.Errorf("Expected respondedGame.RpsGame.Status to be %s, got %s", models.RpsGameStatusCompleted, respondedGame.RpsGame.Status)
		}
		if respondedGame.RequestingParticipant.Result != models.RpsParticipantResultLose {
			t.Errorf("Expected respondedGame.RequestingParticipant.Result to be %s, got %s", models.RpsParticipantResultLose, respondedGame.RequestingParticipant.Result)
		}
		if respondedGame.InvitedParticipant.Result != models.RpsParticipantResultWin {
			t.Errorf("Expected respondedGame.InvitedParticipant.Result to be %s, got %s", models.RpsParticipantResultWin, respondedGame.InvitedParticipant.Result)
		}
	})
}

func TestDbRpsGameService_RespondToGameRequest_Success_InvitedPlayer_Lose(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		betting := NewDbBettingService(adapter, ledger)
		rpsService := NewDbRpsGameService(adapter, betting)
		player1 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("player1@gmail.com"))
		player2 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("player2@gmail.com"))
		requestInput := &RpsGameRequestInput{
			RequestingPlayerID:   player1.ID,
			InvitedPlayerID:      player2.ID,
			RequestingPlayerMove: models.RpsParticipantMovePaper,
			DurationSeconds:      60 * 60 * 24 * 7,
		}
		game, err := rpsService.RequestGame(ctx, requestInput)
		if err != nil {
			t.Fatalf("RequestGame() error = %v", err)
		}

		respondInput := &GameRequestResponse{
			InvitedPlayerID: player2.ID,
			GameID:          game.RpsGame.ID,
			Status:          models.RpsGameStatusCompleted,
			Move:            models.RpsParticipantMoveRock,
		}
		respondedGame, err := rpsService.RespondToGameRequest(ctx, respondInput)
		if err != nil {
			t.Fatalf("RespondToGameRequest() error = %v", err)
		}
		if respondedGame.RpsGame.ID != game.RpsGame.ID {
			t.Errorf("Expected respondedgame.RpsGame.ID to be %s, got %s", game.RpsGame.ID, respondedGame.RpsGame.ID)
		}
		if respondedGame.RpsGame.Status != models.RpsGameStatusCompleted {
			t.Errorf("Expected respondedGame.RpsGame.Status to be %s, got %s", models.RpsGameStatusCompleted, respondedGame.RpsGame.Status)
		}
		if respondedGame.RequestingParticipant.Result != models.RpsParticipantResultWin {
			t.Errorf("Expected respondedGame.RequestingParticipant.Result to be %s, got %s", models.RpsParticipantResultWin, respondedGame.RequestingParticipant.Result)
		}
		if respondedGame.InvitedParticipant.Result != models.RpsParticipantResultLose {
			t.Errorf("Expected respondedGame.InvitedParticipant.Result to be %s, got %s", models.RpsParticipantResultLose, respondedGame.InvitedParticipant.Result)
		}
	})
}

func TestDbRpsGameService_RespondToGameRequest_Success_InvitedPlayer_Tie(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		betting := NewDbBettingService(adapter, ledger)
		rpsService := NewDbRpsGameService(adapter, betting)
		player1 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("player1@gmail.com"))
		player2 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("player2@gmail.com"))
		requestInput := &RpsGameRequestInput{
			RequestingPlayerID:   player1.ID,
			InvitedPlayerID:      player2.ID,
			RequestingPlayerMove: models.RpsParticipantMovePaper,
			DurationSeconds:      60 * 60 * 24 * 7,
		}
		game, err := rpsService.RequestGame(ctx, requestInput)
		if err != nil {
			t.Fatalf("RequestGame() error = %v", err)
		}

		respondInput := &GameRequestResponse{
			InvitedPlayerID: player2.ID,
			GameID:          game.RpsGame.ID,
			Status:          models.RpsGameStatusCompleted,
			Move:            models.RpsParticipantMovePaper,
		}
		respondedGame, err := rpsService.RespondToGameRequest(ctx, respondInput)
		if err != nil {
			t.Fatalf("RespondToGameRequest() error = %v", err)
		}
		if respondedGame.RpsGame.ID != game.RpsGame.ID {
			t.Errorf("Expected respondedgame.RpsGame.ID to be %s, got %s", game.RpsGame.ID, respondedGame.RpsGame.ID)
		}
		if respondedGame.RpsGame.Status != models.RpsGameStatusCompleted {
			t.Errorf("Expected respondedGame.RpsGame.Status to be %s, got %s", models.RpsGameStatusCompleted, respondedGame.RpsGame.Status)
		}
		if respondedGame.RequestingParticipant.Result != models.RpsParticipantResultTie {
			t.Errorf("Expected respondedGame.RequestingParticipant.Result to be %s, got %s", models.RpsParticipantResultTie, respondedGame.RequestingParticipant.Result)
		}
		if respondedGame.InvitedParticipant.Result != models.RpsParticipantResultTie {
			t.Errorf("Expected respondedGame.InvitedParticipant.Result to be %s, got %s", models.RpsParticipantResultTie, respondedGame.InvitedParticipant.Result)
		}
	})
}

func TestDbRpsGameService_RespondToGameRequest_Fail_Expired(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		betting := NewDbBettingService(adapter, ledger)
		rpsService := NewDbRpsGameService(adapter, betting)
		player1 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("player1@gmail.com"))
		player2 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("player2@gmail.com"))
		requestInput := &RpsGameRequestInput{
			RequestingPlayerID:   player1.ID,
			InvitedPlayerID:      player2.ID,
			RequestingPlayerMove: models.RpsParticipantMovePaper,
			DurationSeconds:      GameDurationSeconds,
		}
		game, err := rpsService.RequestGame(ctx, requestInput)
		if err != nil {
			t.Fatalf("RequestGame() error = %v", err)
		}
		expireGameInDb(t, ctx, db, game.RpsGame.ID)
		respondInput := &GameRequestResponse{
			InvitedPlayerID: player2.ID,
			GameID:          game.RpsGame.ID,
			Status:          models.RpsGameStatusCompleted,
			Move:            models.RpsParticipantMovePaper,
		}
		_, err = rpsService.RespondToGameRequest(ctx, respondInput)
		if err == nil {
			t.Fatalf("RespondToGameRequest() error = %v", err)
		}
		if err.Error() != "game expired" {
			t.Errorf("Expected error to be 'game expired', got %s", err.Error())
		}
	})
}

// mustFundPlayerWallet is a test helper that credits a user-linked player's wallet.
func mustFundPlayerWallet(t *testing.T, ctx context.Context, adapter stores.StorageAdapterInterface, ledger LedgerService, userID *uuid.UUID, amount int64) {
	t.Helper()
	issuance, err := ledger.GetSystemAccount(ctx, models.SystemAccountPointsIssuance)
	if err != nil {
		t.Fatalf("mustFundPlayerWallet: get issuance account: %v", err)
	}
	wallet, err := ledger.GetOrCreateUserWallet(ctx, *userID)
	if err != nil {
		t.Fatalf("mustFundPlayerWallet: get wallet: %v", err)
	}
	_, err = ledger.PostTransfer(ctx, PostTransferInput{
		LedgerCode:      "POINTS",
		DebitAccountID:  issuance.ID,
		CreditAccountID: wallet.ID,
		Amount:          amount,
		TransferCode:    models.TransferCodePurchase,
	})
	if err != nil {
		t.Fatalf("mustFundPlayerWallet: post transfer: %v", err)
	}
}

func TestDbRpsGameService_Betting_RequestGame_WithoutHostUserID_Fails(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		betting := NewDbBettingService(adapter, ledger)
		rpsService := NewDbRpsGameService(adapter, betting)

		host := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("nouser@example.com"))
		guest := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("nouser2@example.com"))

		betAmount := int64(50)
		_, err := rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   host.ID,
			InvitedPlayerID:      guest.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      3600,
			BetAmount:            &betAmount,
			HostUserID:           nil, // missing — should fail
		})
		if err == nil {
			t.Fatal("expected error when BetAmount set but HostUserID is nil")
		}
	})
}

func TestDbRpsGameService_Betting_RequestGame_WrongHostUserID_Fails(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		betting := NewDbBettingService(adapter, ledger)
		rpsService := NewDbRpsGameService(adapter, betting)

		host := stores.MustCreatePlayer(t, ctx, adapter.Gaming(),
			stores.WithPlayerEmail("wronguid_host@example.com"),
			stores.WithUserID(mustCreateUser(t, ctx, adapter, "wronguid_host@example.com").ID),
		)
		guest := stores.MustCreatePlayer(t, ctx, adapter.Gaming(),
			stores.WithPlayerEmail("wronguid_guest@example.com"),
		)
		// A different user — not linked to host player.
		otherUser := mustCreateUser(t, ctx, adapter, "other@example.com")

		betAmount := int64(50)
		_, err := rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   host.ID,
			InvitedPlayerID:      guest.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      3600,
			BetAmount:            &betAmount,
			HostUserID:           &otherUser.ID, // wrong user
		})
		if err == nil {
			t.Fatal("expected error when HostUserID does not match requesting player, got nil")
		}
	})
}

func TestDbRpsGameService_RequestGame_SelfPlay_Rejected(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		betting := NewDbBettingService(adapter, ledger)
		rpsService := NewDbRpsGameService(adapter, betting)

		player := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("selfplay@example.com"))

		_, err := rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   player.ID,
			InvitedPlayerID:      player.ID, // same player
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      3600,
		})
		if err == nil {
			t.Fatal("expected error when player challenges themselves, got nil")
		}
		if err.Error() != "cannot challenge yourself" {
			t.Errorf("unexpected error message: %v", err)
		}
	})
}

func TestDbRpsGameService_Betting_GuestBetTransferID_SavedAfterSettle(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		betting := NewDbBettingService(adapter, ledger)
		rpsService := NewDbRpsGameService(adapter, betting)

		host := stores.MustCreatePlayer(t, ctx, adapter.Gaming(),
			stores.WithPlayerEmail("bhost_gid@example.com"),
			stores.WithUserID(mustCreateUser(t, ctx, adapter, "bhost_gid@example.com").ID),
		)
		guest := stores.MustCreatePlayer(t, ctx, adapter.Gaming(),
			stores.WithPlayerEmail("bguest_gid@example.com"),
			stores.WithUserID(mustCreateUser(t, ctx, adapter, "bguest_gid@example.com").ID),
		)

		mustFundPlayerWallet(t, ctx, adapter, ledger, host.UserID, 500)
		mustFundPlayerWallet(t, ctx, adapter, ledger, guest.UserID, 500)

		betAmount := int64(100)
		game, err := rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   host.ID,
			InvitedPlayerID:      guest.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      60 * 60 * 24,
			BetAmount:            &betAmount,
			HostUserID:           host.UserID,
		})
		if err != nil {
			t.Fatalf("RequestGame() error = %v", err)
		}

		responded, err := rpsService.RespondToGameRequest(ctx, &GameRequestResponse{
			InvitedPlayerID: guest.ID,
			GameID:          game.RpsGame.ID,
			Status:          models.RpsGameStatusCompleted,
			Move:            models.RpsParticipantMoveRock, // tie
		})
		if err != nil {
			t.Fatalf("RespondToGameRequest() error = %v", err)
		}

		if responded.RpsGame.GuestBetTransferID == nil {
			t.Error("expected GuestBetTransferID to be set after bet settlement")
		}
	})
}

func TestDbRpsGameService_ExpireGamesAndRefundBets_IgnoresNoBetGames(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		betting := NewDbBettingService(adapter, ledger)
		rpsService := NewDbRpsGameService(adapter, betting)

		player1 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("nobet_p1@example.com"))
		player2 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("nobet_p2@example.com"))

		// Game with no bet, expired.
		noBetGame, err := rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   player1.ID,
			InvitedPlayerID:      player2.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      GameDurationSeconds,
		})
		if err != nil {
			t.Fatalf("RequestGame() error = %v", err)
		}
		expireGameInDb(t, ctx, db, noBetGame.RpsGame.ID)

		processed, err := rpsService.ExpireGamesAndRefundBets(ctx)
		if err != nil {
			t.Fatalf("ExpireGamesAndRefundBets() error = %v", err)
		}
		// No-bet games are not touched by the sweep.
		if processed != 0 {
			t.Errorf("processed = %d, want 0 (no-bet game should be ignored)", processed)
		}
	})
}

func TestDbRpsGameService_ExpireGamesAndRefundBets_RefundsBothEscrows(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		betting := NewDbBettingService(adapter, ledger)
		rpsService := NewDbRpsGameService(adapter, betting)

		host := stores.MustCreatePlayer(t, ctx, adapter.Gaming(),
			stores.WithPlayerEmail("both_host@example.com"),
			stores.WithUserID(mustCreateUser(t, ctx, adapter, "both_host@example.com").ID),
		)
		guest := stores.MustCreatePlayer(t, ctx, adapter.Gaming(),
			stores.WithPlayerEmail("both_guest@example.com"),
			stores.WithUserID(mustCreateUser(t, ctx, adapter, "both_guest@example.com").ID),
		)

		mustFundPlayerWallet(t, ctx, adapter, ledger, host.UserID, 500)
		mustFundPlayerWallet(t, ctx, adapter, ledger, guest.UserID, 500)

		betAmount := int64(100)
		game, err := rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   host.ID,
			InvitedPlayerID:      guest.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      GameDurationSeconds,
			BetAmount:            &betAmount,
			HostUserID:           host.UserID,
		})
		if err != nil {
			t.Fatalf("RequestGame() error = %v", err)
		}
		expireGameInDb(t, ctx, db, game.RpsGame.ID)

		// Manually create a guest pending escrow (normally impossible on a pending game)
		// and inject it onto the game row to simulate the edge-case state.
		escrow, err := ledger.GetSystemAccount(ctx, models.SystemAccountGameEscrow)
		if err != nil {
			t.Fatalf("GetSystemAccount() error = %v", err)
		}
		guestWallet, err := ledger.GetOrCreateUserWallet(ctx, *guest.UserID)
		if err != nil {
			t.Fatalf("GetOrCreateUserWallet() error = %v", err)
		}
		refType := models.ReferenceTypeRpsGame
		guestPending, err := ledger.CreatePendingTransfer(ctx, PostTransferInput{
			LedgerCode:      "POINTS",
			DebitAccountID:  guestWallet.ID,
			CreditAccountID: escrow.ID,
			Amount:          betAmount,
			TransferCode:    models.TransferCodeBetEscrow,
			ReferenceType:   &refType,
			ReferenceID:     &game.RpsGame.ID,
		})
		if err != nil {
			t.Fatalf("CreatePendingTransfer(guest) error = %v", err)
		}

		// Inject GuestBetTransferID onto the game row directly, then backdate
		// the expiry (UpdateRpsGame overwrites expires_at with the in-memory value).
		game.RpsGame.GuestBetTransferID = &guestPending.ID
		if _, err := adapter.Gaming().UpdateRpsGame(ctx, game.RpsGame); err != nil {
			t.Fatalf("UpdateRpsGame() inject guest transfer error = %v", err)
		}
		expireGameInDb(t, ctx, db, game.RpsGame.ID)

		// Confirm both escrows are held.
		hostAvail, _ := ledger.GetUserAvailableBalance(ctx, *host.UserID)
		guestAvail, _ := ledger.GetUserAvailableBalance(ctx, *guest.UserID)
		if hostAvail != 400 {
			t.Fatalf("host available before sweep = %d, want 400", hostAvail)
		}
		if guestAvail != 400 {
			t.Fatalf("guest available before sweep = %d, want 400", guestAvail)
		}

		processed, err := rpsService.ExpireGamesAndRefundBets(ctx)
		if err != nil {
			t.Fatalf("ExpireGamesAndRefundBets() error = %v", err)
		}
		if processed != 1 {
			t.Errorf("processed = %d, want 1", processed)
		}

		// Both escrows should be released.
		hostAvail, _ = ledger.GetUserAvailableBalance(ctx, *host.UserID)
		guestAvail, _ = ledger.GetUserAvailableBalance(ctx, *guest.UserID)
		if hostAvail != 500 {
			t.Errorf("host available after sweep = %d, want 500", hostAvail)
		}
		if guestAvail != 500 {
			t.Errorf("guest available after sweep = %d, want 500", guestAvail)
		}

		// Game should be cancelled.
		updated, _ := adapter.Gaming().FindRpsGame(ctx, &stores.RpsGameFilter{
			Ids: []uuid.UUID{game.RpsGame.ID},
		})
		if updated.Status != models.RpsGameStatusCancelled {
			t.Errorf("game status = %v, want cancelled", updated.Status)
		}
	})
}

func TestDbRpsGameService_ExpireGamesAndRefundBets_ContinuesOnPerGameError(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		betting := NewDbBettingService(adapter, ledger)
		rpsService := NewDbRpsGameService(adapter, betting)

		hostA := stores.MustCreatePlayer(t, ctx, adapter.Gaming(),
			stores.WithPlayerEmail("sweep_hosta@example.com"),
			stores.WithUserID(mustCreateUser(t, ctx, adapter, "sweep_hosta@example.com").ID),
		)
		hostB := stores.MustCreatePlayer(t, ctx, adapter.Gaming(),
			stores.WithPlayerEmail("sweep_hostb@example.com"),
			stores.WithUserID(mustCreateUser(t, ctx, adapter, "sweep_hostb@example.com").ID),
		)
		// Separate guests so each host/guest pair doesn't violate the one-active-game constraint.
		guestA := stores.MustCreatePlayer(t, ctx, adapter.Gaming(),
			stores.WithPlayerEmail("sweep_guesta@example.com"),
		)
		guestB := stores.MustCreatePlayer(t, ctx, adapter.Gaming(),
			stores.WithPlayerEmail("sweep_guestb@example.com"),
		)

		mustFundPlayerWallet(t, ctx, adapter, ledger, hostA.UserID, 500)
		mustFundPlayerWallet(t, ctx, adapter, ledger, hostB.UserID, 500)

		betAmount := int64(100)

		gameA, err := rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   hostA.ID,
			InvitedPlayerID:      guestA.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      GameDurationSeconds,
			BetAmount:            &betAmount,
			HostUserID:           hostA.UserID,
		})
		if err != nil {
			t.Fatalf("RequestGame A error = %v", err)
		}
		expireGameInDb(t, ctx, db, gameA.RpsGame.ID)

		gameB, err := rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   hostB.ID,
			InvitedPlayerID:      guestB.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      GameDurationSeconds,
			BetAmount:            &betAmount,
			HostUserID:           hostB.UserID,
		})
		if err != nil {
			t.Fatalf("RequestGame B error = %v", err)
		}
		expireGameInDb(t, ctx, db, gameB.RpsGame.ID)

		// Pre-void game A's escrow to force a per-game sweep failure.
		if err := betting.RefundHostBet(ctx, *gameA.RpsGame.HostBetTransferID); err != nil {
			t.Fatalf("RefundHostBet (pre-void) error = %v", err)
		}

		processed, sweepErr := rpsService.ExpireGamesAndRefundBets(ctx)
		if sweepErr == nil {
			t.Error("expected error from failed game A, got nil")
		}
		if processed != 1 {
			t.Errorf("processed = %d, want 1 (only game B should succeed)", processed)
		}

		// Game A: sweep tx rolled back — still pending.
		updatedA, _ := adapter.Gaming().FindRpsGame(ctx, &stores.RpsGameFilter{
			Ids: []uuid.UUID{gameA.RpsGame.ID},
		})
		if updatedA.Status != models.RpsGameStatusPending {
			t.Errorf("game A status = %v, want pending (sweep error should roll back)", updatedA.Status)
		}

		// Game B: swept successfully — cancelled, escrow released.
		updatedB, _ := adapter.Gaming().FindRpsGame(ctx, &stores.RpsGameFilter{
			Ids: []uuid.UUID{gameB.RpsGame.ID},
		})
		if updatedB.Status != models.RpsGameStatusCancelled {
			t.Errorf("game B status = %v, want cancelled", updatedB.Status)
		}
		availB, _ := ledger.GetUserAvailableBalance(ctx, *hostB.UserID)
		if availB != 500 {
			t.Errorf("host B available balance = %d, want 500 (escrow released)", availB)
		}
	})
}

func TestDbRpsGameService_Betting_HostWins_BalancesSettledCorrectly(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		betting := NewDbBettingService(adapter, ledger)
		rpsService := NewDbRpsGameService(adapter, betting)

		host := stores.MustCreatePlayer(t, ctx, adapter.Gaming(),
			stores.WithPlayerEmail("hostwins_host@example.com"),
			stores.WithUserID(mustCreateUser(t, ctx, adapter, "hostwins_host@example.com").ID),
		)
		guest := stores.MustCreatePlayer(t, ctx, adapter.Gaming(),
			stores.WithPlayerEmail("hostwins_guest@example.com"),
			stores.WithUserID(mustCreateUser(t, ctx, adapter, "hostwins_guest@example.com").ID),
		)

		mustFundPlayerWallet(t, ctx, adapter, ledger, host.UserID, 500)
		mustFundPlayerWallet(t, ctx, adapter, ledger, guest.UserID, 500)

		betAmount := int64(100)
		// Host plays paper.
		game, err := rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   host.ID,
			InvitedPlayerID:      guest.ID,
			RequestingPlayerMove: models.RpsParticipantMovePaper,
			DurationSeconds:      GameDurationSeconds,
			BetAmount:            &betAmount,
			HostUserID:           host.UserID,
		})
		if err != nil {
			t.Fatalf("RequestGame() error = %v", err)
		}

		// Guest plays rock — loses.
		responded, err := rpsService.RespondToGameRequest(ctx, &GameRequestResponse{
			InvitedPlayerID: guest.ID,
			GameID:          game.RpsGame.ID,
			Status:          models.RpsGameStatusCompleted,
			Move:            models.RpsParticipantMoveRock,
		})
		if err != nil {
			t.Fatalf("RespondToGameRequest() error = %v", err)
		}
		if responded.RequestingParticipant.Result != models.RpsParticipantResultWin {
			t.Errorf("host result = %v, want win", responded.RequestingParticipant.Result)
		}
		if responded.InvitedParticipant.Result != models.RpsParticipantResultLose {
			t.Errorf("guest result = %v, want lose", responded.InvitedParticipant.Result)
		}

		// Host gains 100 → 600; guest loses 100 → 400.
		hostBal, err := ledger.GetUserBalance(ctx, *host.UserID)
		if err != nil {
			t.Fatalf("GetUserBalance(host): %v", err)
		}
		if hostBal != 600 {
			t.Errorf("host balance = %d, want 600", hostBal)
		}
		guestBal, err := ledger.GetUserBalance(ctx, *guest.UserID)
		if err != nil {
			t.Fatalf("GetUserBalance(guest): %v", err)
		}
		if guestBal != 400 {
			t.Errorf("guest balance = %d, want 400", guestBal)
		}
	})
}

func TestDbRpsGameService_CreatePlayerByParams_Success(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		betting := NewDbBettingService(adapter, ledger)
		rpsService := NewDbRpsGameService(adapter, betting)

		user := mustCreateUser(t, ctx, adapter, "newplayer@example.com")
		player, err := rpsService.CreatePlayerByParams(ctx, &PlayerFindParams{
			Email:  "newplayer@example.com",
			UserID: &user.ID,
		})
		if err != nil {
			t.Fatalf("CreatePlayerByParams() error = %v", err)
		}
		if player == nil {
			t.Fatal("CreatePlayerByParams() returned nil player")
		}
		if player.Email != "newplayer@example.com" {
			t.Errorf("player.Email = %q, want %q", player.Email, "newplayer@example.com")
		}
		if player.UserID == nil || *player.UserID != user.ID {
			t.Errorf("player.UserID = %v, want %v", player.UserID, user.ID)
		}
	})
}

func TestDbRpsGameService_FindPlayerByParams_Found(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		betting := NewDbBettingService(adapter, ledger)
		rpsService := NewDbRpsGameService(adapter, betting)

		// Create a player first.
		stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("findme@example.com"))

		found, err := rpsService.FindPlayerByParams(ctx, &PlayerFindParams{Email: "findme@example.com"})
		if err != nil {
			t.Fatalf("FindPlayerByParams() error = %v", err)
		}
		if found == nil {
			t.Fatal("FindPlayerByParams() returned nil, want player")
		}
		if found.Email != "findme@example.com" {
			t.Errorf("found.Email = %q, want %q", found.Email, "findme@example.com")
		}
	})
}

func TestDbRpsGameService_FindPlayerByParams_NotFound(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		betting := NewDbBettingService(adapter, ledger)
		rpsService := NewDbRpsGameService(adapter, betting)

		found, err := rpsService.FindPlayerByParams(ctx, &PlayerFindParams{Email: "nobody@example.com"})
		if err != nil {
			t.Fatalf("FindPlayerByParams() error = %v", err)
		}
		if found != nil {
			t.Errorf("FindPlayerByParams() returned %v, want nil", found)
		}
	})
}

func TestDbRpsGameService_PlayerCanPlayWithPlayer_DeclinedFriendship(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		betting := NewDbBettingService(adapter, ledger)
		rpsService := NewDbRpsGameService(adapter, betting)

		p1 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("decline_p1@example.com"))
		p2 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("decline_p2@example.com"))

		stores.MustCreateFriendship(t, ctx, adapter.Gaming(), p2, p1, stores.WithStatus(models.FriendshipStatusDeclined))

		// Declined friendship should NOT prevent gameplay — only blocks do.
		canPlay, err := rpsService.PlayerCanPlayWithPlayer(ctx, p1.ID, p2.ID)
		if err != nil {
			t.Fatalf("PlayerCanPlayWithPlayer() error = %v", err)
		}
		if !canPlay {
			t.Error("PlayerCanPlayWithPlayer() = false, want true for declined friendship")
		}
	})
}

func TestDbRpsGameService_PlayerCanPlayWithPlayer_BlockedByRequester(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		rpsService := NewDbRpsGameService(adapter, NewDbBettingService(adapter, NewDbLedgerService(adapter)))

		p1 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("block_req_p1@example.com"))
		p2 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("block_req_p2@example.com"))

		// p1 blocks p2: requesting=p1, invited=p2
		stores.MustCreateFriendship(t, ctx, adapter.Gaming(), p1, p2, stores.WithStatus(models.FriendshipStatusBlocked))

		canPlay, err := rpsService.PlayerCanPlayWithPlayer(ctx, p1.ID, p2.ID)
		if err != nil {
			t.Fatalf("PlayerCanPlayWithPlayer() error = %v", err)
		}
		if canPlay {
			t.Error("PlayerCanPlayWithPlayer() = true, want false when requester has blocked invited")
		}
	})
}

func TestDbRpsGameService_PlayerCanPlayWithPlayer_BlockedByInvited(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		rpsService := NewDbRpsGameService(adapter, NewDbBettingService(adapter, NewDbLedgerService(adapter)))

		p1 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("block_inv_p1@example.com"))
		p2 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("block_inv_p2@example.com"))

		// p2 blocks p1: requesting=p2, invited=p1 — reverse direction
		stores.MustCreateFriendship(t, ctx, adapter.Gaming(), p2, p1, stores.WithStatus(models.FriendshipStatusBlocked))

		canPlay, err := rpsService.PlayerCanPlayWithPlayer(ctx, p1.ID, p2.ID)
		if err != nil {
			t.Fatalf("PlayerCanPlayWithPlayer() error = %v", err)
		}
		if canPlay {
			t.Error("PlayerCanPlayWithPlayer() = true, want false when invited has blocked requester")
		}
	})
}

func TestDbRpsGameService_PlayerCanPlayWithPlayer_Strangers(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		rpsService := NewDbRpsGameService(adapter, NewDbBettingService(adapter, NewDbLedgerService(adapter)))

		p1 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("stranger_p1@example.com"))
		p2 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("stranger_p2@example.com"))

		canPlay, err := rpsService.PlayerCanPlayWithPlayer(ctx, p1.ID, p2.ID)
		if err != nil {
			t.Fatalf("PlayerCanPlayWithPlayer() error = %v", err)
		}
		if !canPlay {
			t.Error("PlayerCanPlayWithPlayer() = false, want true for players with no relationship")
		}
	})
}

func TestDbRpsGameService_PlayerCanPlayWithPlayer_AcceptedFriendship(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		ledger := NewDbLedgerService(adapter)
		betting := NewDbBettingService(adapter, ledger)
		rpsService := NewDbRpsGameService(adapter, betting)

		p1 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("accept_p1@example.com"))
		p2 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("accept_p2@example.com"))

		stores.MustCreateFriendship(t, ctx, adapter.Gaming(), p2, p1, stores.WithStatus(models.FriendshipStatusAccepted))

		canPlay, err := rpsService.PlayerCanPlayWithPlayer(ctx, p1.ID, p2.ID)
		if err != nil {
			t.Fatalf("PlayerCanPlayWithPlayer() error = %v", err)
		}
		if !canPlay {
			t.Error("PlayerCanPlayWithPlayer() = false, want true for accepted friendship")
		}
	})
}

func TestDbRpsGameService_RequestGame_BlockedWhenRequesterHasActiveGame(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		rpsService := NewDbRpsGameService(adapter, NewDbBettingService(adapter, NewDbLedgerService(adapter)))

		p1 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("active_p1@example.com"))
		p2 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("active_p2@example.com"))
		p3 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("active_p3@example.com"))

		_, err := rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   p1.ID,
			InvitedPlayerID:      p2.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      3600,
		})
		if err != nil {
			t.Fatalf("first RequestGame() error = %v", err)
		}

		_, err = rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   p1.ID,
			InvitedPlayerID:      p3.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      3600,
		})
		if err == nil {
			t.Fatal("expected error when requester already has active game, got nil")
		}
		if err.Error() != "you already have an active game in progress" {
			t.Errorf("unexpected error message: %q", err.Error())
		}
	})
}

func TestDbRpsGameService_RequestGame_BlockedWhenInvitedHasActiveGame(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		rpsService := NewDbRpsGameService(adapter, NewDbBettingService(adapter, NewDbLedgerService(adapter)))

		p1 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("invactive_p1@example.com"))
		p2 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("invactive_p2@example.com"))
		p3 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("invactive_p3@example.com"))

		_, err := rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   p1.ID,
			InvitedPlayerID:      p2.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      3600,
		})
		if err != nil {
			t.Fatalf("first RequestGame() error = %v", err)
		}

		_, err = rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   p3.ID,
			InvitedPlayerID:      p2.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      3600,
		})
		if err == nil {
			t.Fatal("expected error when invited player already has active game, got nil")
		}
		if err.Error() != "invited player already has an active game in progress" {
			t.Errorf("unexpected error message: %q", err.Error())
		}
	})
}

func TestDbRpsGameService_RequestGame_AllowedAfterRequesterGameCompleted(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		rpsService := NewDbRpsGameService(adapter, NewDbBettingService(adapter, NewDbLedgerService(adapter)))

		p1 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("reqcomp_p1@example.com"))
		p2 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("reqcomp_p2@example.com"))
		p3 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("reqcomp_p3@example.com"))

		first, err := rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   p1.ID,
			InvitedPlayerID:      p2.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      3600,
		})
		if err != nil {
			t.Fatalf("first RequestGame() error = %v", err)
		}
		_, err = rpsService.RespondToGameRequest(ctx, &GameRequestResponse{
			InvitedPlayerID: p2.ID,
			GameID:          first.RpsGame.ID,
			Status:          models.RpsGameStatusCompleted,
			Move:            models.RpsParticipantMoveRock,
		})
		if err != nil {
			t.Fatalf("RespondToGameRequest() error = %v", err)
		}

		_, err = rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   p1.ID,
			InvitedPlayerID:      p3.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      3600,
		})
		if err != nil {
			t.Fatalf("second RequestGame() after completion should succeed, got error: %v", err)
		}
	})
}

func TestDbRpsGameService_RequestGame_AllowedAfterRequesterGameCancelled(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		rpsService := NewDbRpsGameService(adapter, NewDbBettingService(adapter, NewDbLedgerService(adapter)))

		p1 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("reqcanc_p1@example.com"))
		p2 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("reqcanc_p2@example.com"))
		p3 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("reqcanc_p3@example.com"))

		first, err := rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   p1.ID,
			InvitedPlayerID:      p2.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      3600,
		})
		if err != nil {
			t.Fatalf("first RequestGame() error = %v", err)
		}
		_, err = rpsService.RespondToGameRequest(ctx, &GameRequestResponse{
			InvitedPlayerID: p2.ID,
			GameID:          first.RpsGame.ID,
			Status:          models.RpsGameStatusCancelled,
		})
		if err != nil {
			t.Fatalf("RespondToGameRequest(cancel) error = %v", err)
		}

		_, err = rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   p1.ID,
			InvitedPlayerID:      p3.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      3600,
		})
		if err != nil {
			t.Fatalf("second RequestGame() after cancellation should succeed, got error: %v", err)
		}
	})
}

func TestDbRpsGameService_RequestGame_AllowedAfterInvitedGameCompleted(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		rpsService := NewDbRpsGameService(adapter, NewDbBettingService(adapter, NewDbLedgerService(adapter)))

		p1 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("invcomp_p1@example.com"))
		p2 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("invcomp_p2@example.com"))
		p3 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("invcomp_p3@example.com"))

		first, err := rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   p1.ID,
			InvitedPlayerID:      p2.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      3600,
		})
		if err != nil {
			t.Fatalf("first RequestGame() error = %v", err)
		}
		_, err = rpsService.RespondToGameRequest(ctx, &GameRequestResponse{
			InvitedPlayerID: p2.ID,
			GameID:          first.RpsGame.ID,
			Status:          models.RpsGameStatusCompleted,
			Move:            models.RpsParticipantMoveScissors,
		})
		if err != nil {
			t.Fatalf("RespondToGameRequest() error = %v", err)
		}

		// p2 was the invited player — should now be free to join a new game
		_, err = rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   p3.ID,
			InvitedPlayerID:      p2.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      3600,
		})
		if err != nil {
			t.Fatalf("RequestGame() inviting p2 after completion should succeed, got error: %v", err)
		}
	})
}

func TestDbRpsGameService_RequestGame_AllowedAfterInvitedGameCancelled(t *testing.T) {
	t.Parallel()
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		adapter := stores.NewDbAdapterDecorators(db)
		rpsService := NewDbRpsGameService(adapter, NewDbBettingService(adapter, NewDbLedgerService(adapter)))

		p1 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("invcanc_p1@example.com"))
		p2 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("invcanc_p2@example.com"))
		p3 := stores.MustCreatePlayer(t, ctx, adapter.Gaming(), stores.WithPlayerEmail("invcanc_p3@example.com"))

		first, err := rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   p1.ID,
			InvitedPlayerID:      p2.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      3600,
		})
		if err != nil {
			t.Fatalf("first RequestGame() error = %v", err)
		}
		_, err = rpsService.RespondToGameRequest(ctx, &GameRequestResponse{
			InvitedPlayerID: p2.ID,
			GameID:          first.RpsGame.ID,
			Status:          models.RpsGameStatusCancelled,
		})
		if err != nil {
			t.Fatalf("RespondToGameRequest(cancel) error = %v", err)
		}

		// p2 was the invited player — should now be free to join a new game
		_, err = rpsService.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   p3.ID,
			InvitedPlayerID:      p2.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      3600,
		})
		if err != nil {
			t.Fatalf("RequestGame() inviting p2 after cancellation should succeed, got error: %v", err)
		}
	})
}

// TestRespondToGameRequest_Atomic verifies that a failure during the UpdateRpsParticipant
// step rolls back the entire RespondToGameRequest — the game must remain pending and the
// participant status must be unchanged.
func TestRespondToGameRequest_Atomic(t *testing.T) {
	t.Parallel()
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		gamingDec := stores.NewDbGamingStoreDecorator(db)
		adapter := stores.NewDbAdapterDecorators(db)
		adapter.GamingFunc = gamingDec

		ledger := NewDbLedgerService(adapter)
		betting := NewDbBettingService(adapter, ledger)
		svc := NewDbRpsGameService(adapter, betting)

		var p1, p2 *models.Player
		if err := adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
			p1 = stores.MustCreatePlayer(t, txCtx, adapter.Gaming(), stores.WithPlayerEmail("atomic_p1@example.com"))
			p2 = stores.MustCreatePlayer(t, txCtx, adapter.Gaming(), stores.WithPlayerEmail("atomic_p2@example.com"))
			return nil
		}); err != nil {
			t.Fatalf("setup: %v", err)
		}

		game, err := svc.RequestGame(ctx, &RpsGameRequestInput{
			RequestingPlayerID:   p1.ID,
			InvitedPlayerID:      p2.ID,
			RequestingPlayerMove: models.RpsParticipantMoveRock,
			DurationSeconds:      3600,
		})
		if err != nil {
			t.Fatalf("RequestGame: %v", err)
		}

		// Inject a failure on UpdateRpsParticipant so the game status write
		// succeeds but the participant write fails — rolling back the transaction.
		gamingDec.UpdateRpsParticipantFunc = func(_ context.Context, _ *models.RpsParticipant) (*models.RpsParticipant, error) {
			return nil, fmt.Errorf("injected participant update error")
		}

		_, err = svc.RespondToGameRequest(ctx, &GameRequestResponse{
			InvitedPlayerID: p2.ID,
			GameID:          game.RpsGame.ID,
			Status:          models.RpsGameStatusCompleted,
			Move:            models.RpsParticipantMoveScissors,
		})
		if err == nil {
			t.Fatal("expected error from RespondToGameRequest, got nil")
		}

		gamingDec.UpdateRpsParticipantFunc = nil

		// Game must still be pending — the write was rolled back.
		updated, err := adapter.Gaming().FindRpsGame(ctx, &stores.RpsGameFilter{
			Ids: []uuid.UUID{game.RpsGame.ID},
		})
		if err != nil {
			t.Fatalf("FindRpsGame after rollback: %v", err)
		}
		if updated.Status != models.RpsGameStatusPending {
			t.Errorf("game status = %v, want pending (should have been rolled back)", updated.Status)
		}
	})
}

func mustCreateUser(t *testing.T, ctx context.Context, adapter stores.StorageAdapterInterface, email string) *models.User {
	t.Helper()
	user, err := adapter.User().CreateUser(ctx, &models.User{Email: email})
	if err != nil {
		t.Fatalf("mustCreateUser(%s): %v", email, err)
	}
	return user
}
