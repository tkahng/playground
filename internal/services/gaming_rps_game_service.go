package services

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/apierrors"
	"github.com/tkahng/playground/internal/database/repository"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/notification"
	"github.com/tkahng/playground/internal/stores"
)

const (
	HouseMaxBet         int64         = 500
	HouseCooldown       time.Duration = 3 * time.Second
	HouseWinsMessage                  = "House always wins."
	GameDurationSeconds int64         = 3 * 24 * 60 * 60 // 3 days
)

type PlayerFindParams struct {
	Email  string
	UserID *uuid.UUID
}

type ChallengeHouseInput struct {
	RequestingPlayerID   uuid.UUID
	RequestingPlayerMove models.RpsParticipantMove
	BetAmount            *int64
	HostUserID           *uuid.UUID
}

type ChallengeHouseResult struct {
	Game           *RpsGameWithParticipants
	HouseMessage   *string
	CooldownEndsAt time.Time
}

type RpsGameService interface {
	// player
	FindPlayerByParams(ctx context.Context, params *PlayerFindParams) (*models.Player, error)
	CreatePlayerByParams(ctx context.Context, params *PlayerFindParams) (*models.Player, error)
	// friendship
	PlayerCanPlayWithPlayer(ctx context.Context, requestingPlayerID uuid.UUID, invitedPlayerID uuid.UUID) (bool, error)
	// rps game
	FindRpsGameWithParticipants(ctx context.Context, gameID uuid.UUID) (*RpsGameWithParticipants, error)
	RequestGame(ctx context.Context, input *RpsGameRequestInput) (*RpsGameWithParticipants, error)
	RespondToGameRequest(ctx context.Context, input *GameRequestResponse) (*RpsGameWithParticipants, error)
	// CancelGame lets the host retract a pending challenge before the guest responds.
	// If a bet escrow was placed it is refunded. Only the host may call this.
	CancelGame(ctx context.Context, gameID uuid.UUID, requestingPlayerID uuid.UUID) (*RpsGameWithParticipants, error)
	// ChallengeHouse creates and immediately resolves a game against the house bot.
	// The house picks a random move; the result is returned synchronously.
	ChallengeHouse(ctx context.Context, input *ChallengeHouseInput) (*ChallengeHouseResult, error)
	// ExpireGamesAndRefundBets finds all pending bet games whose expiry has passed,
	// marks each cancelled, voids the host's pending escrow transfer, and tells both players.
	ExpireGamesAndRefundBets(ctx context.Context) (int, error)
	// rematch
	RequestRematch(ctx context.Context, input *RematchRequestInput) (*models.RpsRematchRequest, error)
	AcceptRematch(ctx context.Context, input *RematchAcceptInput) (*models.RpsRematchRequest, error)
	DeclineRematch(ctx context.Context, rematchID uuid.UUID, invitedPlayerID uuid.UUID) (*models.RpsRematchRequest, error)
	// ExpireRematches marks old rematch requests as expired and tells both players.
	ExpireRematches(ctx context.Context) (int, error)
}

type DbRpsGameService struct {
	adapter         stores.StorageAdapterInterface
	betting         BettingService
	notifier        PlayerNotifier
	houseThinkDelay time.Duration
}

func (d *DbRpsGameService) WithHouseThinkDelay(delay time.Duration) *DbRpsGameService {
	d.houseThinkDelay = delay
	return d
}

// WithPlayerNotifier sets who tells the players about games and rematches that expire.
func (d *DbRpsGameService) WithPlayerNotifier(notifier PlayerNotifier) *DbRpsGameService {
	d.notifier = notifier
	return d
}

// CreatePlayerByParams implements [RpsGameService].
func (d *DbRpsGameService) CreatePlayerByParams(ctx context.Context, params *PlayerFindParams) (*models.Player, error) {
	return d.adapter.Gaming().CreatePlayer(ctx, &models.Player{
		UserID: params.UserID,
		Email:  params.Email,
	})
}

// FindPlayerByParams implements [RpsGameService].
func (d *DbRpsGameService) FindPlayerByParams(ctx context.Context, params *PlayerFindParams) (*models.Player, error) {
	return d.adapter.Gaming().FindPlayer(ctx, &stores.PlayersFilter{
		Emails: []string{params.Email},
	})
}

// PlayerCanPlayWithPlayer returns false when either player has blocked the other.
func (d *DbRpsGameService) PlayerCanPlayWithPlayer(ctx context.Context, requestingPlayerID uuid.UUID, invitedPlayerID uuid.UUID) (bool, error) {
	pair := [2]uuid.UUID{requestingPlayerID, invitedPlayerID}
	f, err := d.adapter.Gaming().FindFriendship(ctx, &stores.FriendshipFilter{
		PlayerPair: &pair,
		Statuses:   []models.FriendshipStatus{models.FriendshipStatusBlocked},
	})
	if err != nil {
		return false, err
	}
	return f == nil, nil
}

var _ RpsGameService = (*DbRpsGameService)(nil)

func NewDbRpsGameService(adapter stores.StorageAdapterInterface, betting BettingService) *DbRpsGameService {
	return &DbRpsGameService{
		adapter: adapter,
		betting: betting,
	}
}

type RpsGameRequestInput struct {
	RequestingPlayerID   uuid.UUID
	InvitedPlayerID      uuid.UUID
	RequestingPlayerMove models.RpsParticipantMove
	DurationSeconds      int64
	// BetAmount is the number of points each player wagers.
	// nil means no bet. The requesting player (host) must have sufficient balance.
	BetAmount *int64
	// HostUserID is required when BetAmount is set; it identifies the wallet owner.
	HostUserID *uuid.UUID
}

func (d *DbRpsGameService) playerHasActiveGame(ctx context.Context, playerID uuid.UUID) (bool, error) {
	count, err := d.adapter.Gaming().CountRpsGames(ctx, &stores.RpsGameFilter{
		ParticipantIds: []uuid.UUID{playerID},
		Statuses:       []models.RpsGameStatus{models.RpsGameStatusPending},
	})
	if err != nil {
		return false, fmt.Errorf("check active game for player %s: %w", playerID, err)
	}
	return count > 0, nil
}

// reservePlayers locks both players for a new game, and refuses if one of them already has a
// pending one. Two requests for the same player wait for each other here, so the second sees the
// first one's game. The rows are always locked in the same order, so that they can't deadlock.
//
// Lock a rematch request before its players, and never lock a player while holding a game.
func (d *DbRpsGameService) reservePlayers(txCtx context.Context, hostID, guestID uuid.UUID) error {
	ids := []uuid.UUID{hostID, guestID}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	for _, id := range ids {
		if _, err := d.adapter.Gaming().FindPlayerForUpdate(txCtx, id); err != nil {
			return fmt.Errorf("lock player %s: %w", id, err)
		}
	}

	if active, err := d.playerHasActiveGame(txCtx, hostID); err != nil {
		return err
	} else if active {
		return apierrors.Conflict("you already have an active game in progress")
	}
	if active, err := d.playerHasActiveGame(txCtx, guestID); err != nil {
		return err
	} else if active {
		return apierrors.Conflict("the other player already has an active game in progress")
	}
	return nil
}

func (d *DbRpsGameService) RequestGame(ctx context.Context, input *RpsGameRequestInput) (*RpsGameWithParticipants, error) {
	if input.RequestingPlayerID == input.InvitedPlayerID {
		return nil, apierrors.BadRequest("cannot challenge yourself")
	}
	// Validate betting prerequisites upfront — these don't touch the DB.
	if input.BetAmount != nil {
		if *input.BetAmount <= 0 {
			return nil, errors.New("bet amount must be positive")
		}
		if input.HostUserID == nil {
			return nil, errors.New("bet requires a registered host user (HostUserID)")
		}
		if d.betting == nil {
			return nil, errors.New("betting service is not available")
		}
	}

	// All DB checks and writes run inside a single transaction.
	// The partial unique index on (player_id) WHERE status='pending' is a
	// DB-level backstop for the guest slot that survives any future refactors.
	var gameWithParticipants *RpsGameWithParticipants
	txErr := d.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		if err := d.reservePlayers(txCtx, input.RequestingPlayerID, input.InvitedPlayerID); err != nil {
			return err
		}

		if input.BetAmount != nil {
			hostPlayer, err := d.adapter.Gaming().FindPlayer(txCtx, &stores.PlayersFilter{
				Ids: []uuid.UUID{input.RequestingPlayerID},
			})
			if err != nil {
				return fmt.Errorf("look up requesting player: %w", err)
			}
			if hostPlayer == nil || hostPlayer.UserID == nil || *hostPlayer.UserID != *input.HostUserID {
				return errors.New("HostUserID does not match the requesting player's registered user")
			}
		}

		game, err := d.adapter.Gaming().CreateRpsGame(txCtx, &models.RpsGame{
			ExpiresAt: time.Now().UTC().Add(time.Duration(input.DurationSeconds) * time.Second).UTC(),
			Status:    models.RpsGameStatusPending,
			BetAmount: input.BetAmount,
		})
		if err != nil {
			return err
		}

		participants, err := d.adapter.Gaming().CreateRpsParticipants(txCtx, []*models.RpsParticipant{
			{
				PlayerID: input.RequestingPlayerID,
				Move:     input.RequestingPlayerMove,
				GameID:   game.ID,
				Result:   models.RpsParticipantResultTie,
				Status:   models.RpsParticipantStatusCompleted,
				Type:     models.RpsParticipantTypeHost,
			},
			{
				PlayerID: input.InvitedPlayerID,
				Move:     models.RpsParticipantMoveRock,
				Status:   models.RpsParticipantStatusPending,
				Result:   models.RpsParticipantResultTie,
				GameID:   game.ID,
				Type:     models.RpsParticipantTypeGuest,
			},
		})
		if err != nil {
			return err
		}

		gameWithParticipants = &RpsGameWithParticipants{RpsGame: game}
		gameWithParticipants.RpsGame.Participants = participants
		for _, p := range participants {
			if p.Type == models.RpsParticipantTypeGuest {
				gameWithParticipants.InvitedParticipant = p
			}
			if p.Type == models.RpsParticipantTypeHost {
				gameWithParticipants.RequestingParticipant = p
			}
		}

		if input.BetAmount != nil && input.HostUserID != nil {
			hostPending, err := d.betting.PlaceHostBet(txCtx, game.ID, *input.HostUserID, *input.BetAmount)
			if err != nil {
				return fmt.Errorf("place host bet: %w", err)
			}
			game.HostBetTransferID = &hostPending.ID
			updatedGame, err := d.adapter.Gaming().UpdateRpsGame(txCtx, game)
			if err != nil {
				return fmt.Errorf("save host bet transfer id: %w", err)
			}
			gameWithParticipants.RpsGame = updatedGame
		}
		return nil
	})
	if txErr != nil {
		return nil, txErr
	}
	return gameWithParticipants, nil
}

type GameRequestResponse struct {
	InvitedPlayerID uuid.UUID
	GameID          uuid.UUID
	Status          models.RpsGameStatus
	Move            models.RpsParticipantMove
}

func (d *DbRpsGameService) RespondToGameRequest(ctx context.Context, input *GameRequestResponse) (*RpsGameWithParticipants, error) {
	// Validate the status upfront — no DB needed.
	switch input.Status {
	case models.RpsGameStatusCancelled, models.RpsGameStatusCompleted:
	default:
		return nil, apierrors.BadRequest("invalid status")
	}

	// All reads, the row lock, result computation, bet settlement, and writes
	// run inside a single transaction so that a crash between any two steps
	// leaves the database consistent.
	var result *RpsGameWithParticipants
	txErr := d.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		// Lock the game row to prevent concurrent double-settlement.
		lockedGame, err := d.adapter.Gaming().FindRpsGameForUpdate(txCtx, input.GameID)
		if err != nil {
			return err
		}
		if lockedGame == nil {
			return apierrors.NotFound("game not found")
		}

		gameWithParticipants, err := d.FindRpsGameWithParticipants(txCtx, input.GameID)
		if err != nil {
			return err
		}
		if gameWithParticipants.RpsGame.ExpiresAt.UTC().Before(time.Now().UTC()) {
			return apierrors.Gone("game expired")
		}
		if gameWithParticipants.RpsGame.Status != models.RpsGameStatusPending {
			return apierrors.Conflict("game is not pending")
		}
		if gameWithParticipants.InvitedParticipant.PlayerID != input.InvitedPlayerID {
			return errors.New("invited player does not match")
		}

		game := gameWithParticipants.RpsGame
		hasBet := game.BetAmount != nil && *game.BetAmount > 0

		switch input.Status {
		case models.RpsGameStatusCancelled:
			game.Status = models.RpsGameStatusCancelled
			gameWithParticipants.InvitedParticipant.Status = models.RpsParticipantStatusDeclined

			if hasBet && game.HostBetTransferID != nil && d.betting != nil {
				if err := d.betting.RefundHostBet(txCtx, *game.HostBetTransferID); err != nil {
					return fmt.Errorf("refund host bet on cancel: %w", err)
				}
			}

		case models.RpsGameStatusCompleted:
			gameWithParticipants.InvitedParticipant.Move = input.Move
			game.Status = models.RpsGameStatusCompleted
			gameWithParticipants.RequestingParticipant.Status = models.RpsParticipantStatusCompleted
			gameWithParticipants.InvitedParticipant.Status = models.RpsParticipantStatusCompleted

			hostMove := gameWithParticipants.RequestingParticipant.Move
			guestMove := gameWithParticipants.InvitedParticipant.Move
			gameWithParticipants.RequestingParticipant.Result, gameWithParticipants.InvitedParticipant.Result =
				determineRpsResult(hostMove, guestMove)

			if hasBet && game.HostBetTransferID != nil && d.betting != nil {
				hostPlayer := gameWithParticipants.RequestingParticipant.Player
				if hostPlayer == nil || hostPlayer.UserID == nil {
					return errors.New("host player must be a registered user to settle a bet")
				}
				guestPlayer := gameWithParticipants.InvitedParticipant.Player
				if guestPlayer == nil || guestPlayer.UserID == nil {
					return errors.New("guest player must be a registered user to settle a bet")
				}
				if err := d.betting.EnsureGuestCanAffordBet(txCtx, *guestPlayer.UserID, *game.BetAmount); err != nil {
					return fmt.Errorf("guest cannot cover bet: %w", err)
				}
				guestTransferID, err := d.betting.PlaceGuestAndSettle(txCtx, PlaceGuestAndSettleInput{
					GameID:                input.GameID,
					GuestUserID:           *guestPlayer.UserID,
					HostUserID:            *hostPlayer.UserID,
					BetAmount:             *game.BetAmount,
					HostPendingTransferID: *game.HostBetTransferID,
					HostResult:            gameWithParticipants.RequestingParticipant.Result,
					GuestResult:           gameWithParticipants.InvitedParticipant.Result,
				})
				if err != nil {
					return fmt.Errorf("settle bet: %w", err)
				}
				game.GuestBetTransferID = &guestTransferID
			}
		}

		result, err = d.updateGame(txCtx, gameWithParticipants)
		return err
	})
	if txErr != nil {
		return nil, txErr
	}
	return result, nil
}

func (d *DbRpsGameService) CancelGame(ctx context.Context, gameID uuid.UUID, requestingPlayerID uuid.UUID) (*RpsGameWithParticipants, error) {
	var result *RpsGameWithParticipants
	txErr := d.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		locked, err := d.adapter.Gaming().FindRpsGameForUpdate(txCtx, gameID)
		if err != nil {
			return err
		}
		if locked == nil {
			return apierrors.NotFound("game not found")
		}
		if locked.Status != models.RpsGameStatusPending {
			return apierrors.BadRequest("only pending games can be cancelled")
		}

		gwp, err := d.FindRpsGameWithParticipants(txCtx, gameID)
		if err != nil {
			return err
		}
		if gwp.RequestingParticipant == nil || gwp.RequestingParticipant.PlayerID != requestingPlayerID {
			return apierrors.Forbidden("only the host may cancel their own challenge")
		}

		gwp.RpsGame.Status = models.RpsGameStatusCancelled
		gwp.InvitedParticipant.Status = models.RpsParticipantStatusDeclined

		hasBet := gwp.RpsGame.BetAmount != nil && *gwp.RpsGame.BetAmount > 0
		if hasBet && gwp.RpsGame.HostBetTransferID != nil && d.betting != nil {
			if err := d.betting.RefundHostBet(txCtx, *gwp.RpsGame.HostBetTransferID); err != nil {
				return fmt.Errorf("refund host bet on cancel: %w", err)
			}
		}

		result, err = d.updateGame(txCtx, gwp)
		return err
	})
	if txErr != nil {
		return nil, txErr
	}
	return result, nil
}

// updateGame persists the game and both participant rows.
// Callers must invoke this inside a RunInTxCtx block; the three separate UPDATE
// statements are not individually atomic outside a transaction.
func (d *DbRpsGameService) updateGame(ctx context.Context, gameWithParticipants *RpsGameWithParticipants) (*RpsGameWithParticipants, error) {
	gameToUpdate := gameWithParticipants.RpsGame
	requestingParticipant := gameWithParticipants.RequestingParticipant
	invitedParticipant := gameWithParticipants.InvitedParticipant
	updatedGame, err := d.adapter.Gaming().UpdateRpsGame(ctx, gameToUpdate)
	if err != nil {
		return nil, err
	}

	updatedRequestingParticipant, err := d.adapter.Gaming().UpdateRpsParticipant(ctx, requestingParticipant)
	if err != nil {
		return nil, err
	}
	updatedRequestingParticipant.Player = requestingParticipant.Player
	updatedInvitedParticipant, err := d.adapter.Gaming().UpdateRpsParticipant(ctx, invitedParticipant)
	if err != nil {
		return nil, err
	}
	updatedInvitedParticipant.Player = invitedParticipant.Player
	updatedGameWithParticipants := &RpsGameWithParticipants{
		RpsGame:               updatedGame,
		RequestingParticipant: updatedRequestingParticipant,
		InvitedParticipant:    updatedInvitedParticipant,
	}
	return updatedGameWithParticipants, nil
}

type RpsGameWithParticipants struct {
	RpsGame               *models.RpsGame
	RequestingParticipant *models.RpsParticipant
	InvitedParticipant    *models.RpsParticipant
}

// ExpireGamesAndRefundBets finds all pending games whose expiry has passed, marks each
// cancelled, and voids the host's pending escrow transfer if the game has a bet. Guests who
// didn't answer are marked declined, because a player can have only one pending invitation.
// Once a game is saved, both of its players are told.
// Errors from individual games are logged and collected; the sweep continues
// for all remaining games and returns a joined error at the end.
func (d *DbRpsGameService) ExpireGamesAndRefundBets(ctx context.Context) (int, error) {
	expiredGames, err := d.adapter.Gaming().FindExpiredPendingGames(ctx)
	if err != nil {
		return 0, fmt.Errorf("find expired games: %w", err)
	}

	processed := 0
	var errs []error
	for _, game := range expiredGames {
		// The players of the game, if this run expired it.
		var players []uuid.UUID
		txErr := d.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
			// Re-fetch with lock inside the transaction.
			locked, err := d.adapter.Gaming().FindRpsGameForUpdate(txCtx, game.ID)
			if err != nil {
				return err
			}
			if locked == nil || locked.Status != models.RpsGameStatusPending {
				return nil // already handled by another process
			}
			locked.Status = models.RpsGameStatusCancelled
			if _, err := d.adapter.Gaming().UpdateRpsGame(txCtx, locked); err != nil {
				return fmt.Errorf("cancel expired game %s: %w", game.ID, err)
			}
			participants, err := d.adapter.Gaming().FindRpsParticipants(txCtx, &stores.RpsParticipantFilter{
				RpsGameIds: []uuid.UUID{game.ID},
			})
			if err != nil {
				return fmt.Errorf("find players of expired game %s: %w", game.ID, err)
			}
			for _, participant := range participants {
				players = append(players, participant.PlayerID)
				if participant.Status != models.RpsParticipantStatusPending {
					continue
				}
				participant.Status = models.RpsParticipantStatusDeclined
				if _, err := d.adapter.Gaming().UpdateRpsParticipant(txCtx, participant); err != nil {
					return fmt.Errorf("release guest of expired game %s: %w", game.ID, err)
				}
			}
			if d.betting != nil && game.HostBetTransferID != nil {
				if game.GuestBetTransferID != nil {
					if err := d.betting.RefundBothBets(txCtx, *game.HostBetTransferID, *game.GuestBetTransferID); err != nil {
						return fmt.Errorf("refund both bets for expired game %s: %w", game.ID, err)
					}
				} else {
					if err := d.betting.RefundHostBet(txCtx, *game.HostBetTransferID); err != nil {
						return fmt.Errorf("refund host bet for expired game %s: %w", game.ID, err)
					}
				}
			}
			return nil
		})
		if txErr != nil {
			slog.ErrorContext(ctx, "expiry sweep: failed to expire game",
				slog.String("game_id", game.ID.String()),
				slog.Any("error", txErr),
			)
			errs = append(errs, txErr)
			continue
		}
		if len(players) == 0 {
			continue
		}
		processed++
		payload := notification.NewNotificationPayload(
			"Game expired",
			"A game ended because it wasn't answered in time",
			notification.RpsGameExpiredData{GameID: game.ID},
		)
		d.notifyPlayers(ctx, payload.Data.Kind(), payload, players...)
	}
	return processed, errors.Join(errs...)
}

// notifyPlayers tells each player about a change. Call it after the change is saved: the players'
// pages load it right away. A message that can't be sent is logged and changes nothing else.
func (d *DbRpsGameService) notifyPlayers(ctx context.Context, kind string, payload any, playerIDs ...uuid.UUID) {
	if d.notifier == nil {
		return
	}
	for _, playerID := range playerIDs {
		if err := d.notifier.Notify(ctx, playerID, kind, payload); err != nil {
			slog.WarnContext(ctx, "player notify failed",
				slog.String("type", kind), slog.String("player_id", playerID.String()), slog.Any("error", err))
		}
	}
}

var houseMoves = []models.RpsParticipantMove{
	models.RpsParticipantMoveRock,
	models.RpsParticipantMovePaper,
	models.RpsParticipantMoveScissors,
}

func randomHouseMove() models.RpsParticipantMove {
	n, err := rand.Int(rand.Reader, big.NewInt(int64(len(houseMoves))))
	if err != nil {
		// crypto/rand failure is extremely unlikely; fall back deterministically.
		return houseMoves[0]
	}
	return houseMoves[n.Int64()]
}

// determineRpsResult returns (hostResult, houseResult).
func determineRpsResult(hostMove, guestMove models.RpsParticipantMove) (models.RpsParticipantResult, models.RpsParticipantResult) {
	if hostMove == guestMove {
		return models.RpsParticipantResultTie, models.RpsParticipantResultTie
	}
	if (hostMove == models.RpsParticipantMoveRock && guestMove == models.RpsParticipantMoveScissors) ||
		(hostMove == models.RpsParticipantMovePaper && guestMove == models.RpsParticipantMoveRock) ||
		(hostMove == models.RpsParticipantMoveScissors && guestMove == models.RpsParticipantMovePaper) {
		return models.RpsParticipantResultWin, models.RpsParticipantResultLose
	}
	return models.RpsParticipantResultLose, models.RpsParticipantResultWin
}

func (d *DbRpsGameService) ChallengeHouse(ctx context.Context, input *ChallengeHouseInput) (*ChallengeHouseResult, error) {
	// 1. Fetch house player and check it is enabled.
	house, err := GetHousePlayer(ctx, d.adapter)
	if err != nil {
		return nil, fmt.Errorf("get house player: %w", err)
	}
	if !IsHouseEnabled(house.Metadata) {
		return nil, apierrors.Forbidden("house player is currently disabled")
	}

	// 2. Requesting player must not have an active game.
	if active, err := d.playerHasActiveGame(ctx, input.RequestingPlayerID); err != nil {
		return nil, err
	} else if active {
		return nil, apierrors.Conflict("you already have an active game in progress")
	}

	// 3. Cooldown check.
	requester, err := d.adapter.Gaming().FindPlayer(ctx, &stores.PlayersFilter{
		Ids: []uuid.UUID{input.RequestingPlayerID},
	})
	if err != nil {
		return nil, fmt.Errorf("find requesting player: %w", err)
	}
	if requester == nil {
		return nil, apierrors.NotFound("player not found")
	}
	if requester.LastHouseGameAt != nil {
		elapsed := time.Since(*requester.LastHouseGameAt)
		if elapsed < HouseCooldown {
			remaining := HouseCooldown - elapsed
			return nil, apierrors.TooManyRequests(fmt.Sprintf(
				"house cooldown active — try again in %s", remaining.Truncate(time.Second),
			))
		}
	}

	// 4. Bet validation.
	if input.BetAmount != nil {
		if *input.BetAmount <= 0 {
			return nil, apierrors.BadRequest("bet amount must be positive")
		}
		if *input.BetAmount > HouseMaxBet {
			return nil, apierrors.BadRequest(fmt.Sprintf("bet amount cannot exceed %d pts vs the house", HouseMaxBet))
		}
		if input.HostUserID == nil {
			return nil, apierrors.BadRequest("bet requires a registered user (HostUserID)")
		}
		if requester.UserID == nil || *requester.UserID != *input.HostUserID {
			return nil, apierrors.BadRequest("HostUserID does not match the requesting player's registered user")
		}
	}

	// 5. Decide house move before touching the DB.
	houseMove := randomHouseMove()
	hostResult, houseResult := determineRpsResult(input.RequestingPlayerMove, houseMove)
	now := time.Now().UTC()

	var gameResult *RpsGameWithParticipants

	txErr := d.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		// Lock the player, then check the cooldown and the active game again, so that
		// two requests at once can't both pass. The house player is not locked, or
		// all house games would wait for each other.
		lockedRequester, err := d.adapter.Gaming().FindPlayerForUpdate(txCtx, input.RequestingPlayerID)
		if err != nil {
			return fmt.Errorf("lock player: %w", err)
		}
		if lockedRequester == nil {
			return apierrors.NotFound("player not found")
		}
		requester = lockedRequester
		if requester.LastHouseGameAt != nil {
			if time.Since(*requester.LastHouseGameAt) < HouseCooldown {
				remaining := HouseCooldown - time.Since(*requester.LastHouseGameAt)
				return apierrors.TooManyRequests(fmt.Sprintf(
					"house cooldown active — try again in %s", remaining.Truncate(time.Second),
				))
			}
		}
		if active, err := d.playerHasActiveGame(txCtx, input.RequestingPlayerID); err != nil {
			return err
		} else if active {
			return apierrors.Conflict("you already have an active game in progress")
		}

		// Create game (completed immediately — no waiting for guest).
		game, err := d.adapter.Gaming().CreateRpsGame(txCtx, &models.RpsGame{
			ExpiresAt: now.Add(30 * time.Second), // short expiry; game is already done
			Status:    models.RpsGameStatusCompleted,
			BetAmount: input.BetAmount,
		})
		if err != nil {
			return fmt.Errorf("create game: %w", err)
		}

		completedAt := now
		game.CompletedAt = &completedAt

		participants, err := d.adapter.Gaming().CreateRpsParticipants(txCtx, []*models.RpsParticipant{
			{
				PlayerID: input.RequestingPlayerID,
				Move:     input.RequestingPlayerMove,
				GameID:   game.ID,
				Result:   hostResult,
				Status:   models.RpsParticipantStatusCompleted,
				Type:     models.RpsParticipantTypeHost,
			},
			{
				PlayerID: house.ID,
				Move:     houseMove,
				GameID:   game.ID,
				Result:   houseResult,
				Status:   models.RpsParticipantStatusCompleted,
				Type:     models.RpsParticipantTypeGuest,
			},
		})
		if err != nil {
			return fmt.Errorf("create participants: %w", err)
		}

		// Persist completedAt on game.
		game, err = d.adapter.Gaming().UpdateRpsGame(txCtx, game)
		if err != nil {
			return fmt.Errorf("update game: %w", err)
		}

		// Settle bet if one was placed.
		if input.BetAmount != nil && input.HostUserID != nil && d.betting != nil {
			if err := d.betting.EnsureGuestCanAffordBet(txCtx, *input.HostUserID, *input.BetAmount); err != nil {
				return fmt.Errorf("user cannot cover bet: %w", err)
			}
			pending, err := d.betting.PlaceHostBet(txCtx, game.ID, *input.HostUserID, *input.BetAmount)
			if err != nil {
				return fmt.Errorf("place bet: %w", err)
			}
			game.HostBetTransferID = &pending.ID
			if err = d.betting.SettleHouseGame(txCtx, SettleHouseGameInput{
				GameID:                game.ID,
				HostUserID:            *input.HostUserID,
				HostPendingTransferID: pending.ID,
				BetAmount:             *input.BetAmount,
				UserResult:            hostResult,
			}); err != nil {
				return fmt.Errorf("settle house bet: %w", err)
			}
			game, err = d.adapter.Gaming().UpdateRpsGame(txCtx, game)
			if err != nil {
				return fmt.Errorf("save bet transfer id: %w", err)
			}
		}

		// Update cooldown timestamp on the requesting player.
		requester.LastHouseGameAt = &now
		if _, err = d.adapter.Gaming().UpdatePlayer(txCtx, requester); err != nil {
			return fmt.Errorf("update player cooldown: %w", err)
		}

		hostParticipant, guestParticipant := participants[0], participants[1]
		hostParticipant.Player = requester
		guestParticipant.Player = house

		gameResult = &RpsGameWithParticipants{
			RpsGame:               game,
			RequestingParticipant: hostParticipant,
			InvitedParticipant:    guestParticipant,
		}
		return nil
	})
	if txErr != nil {
		return nil, txErr
	}

	// Simulate the house "thinking" (outside the transaction).
	if d.houseThinkDelay > 0 {
		time.Sleep(d.houseThinkDelay)
	}

	result := &ChallengeHouseResult{
		Game:           gameResult,
		CooldownEndsAt: now.Add(HouseCooldown),
	}
	if input.BetAmount != nil && houseResult == models.RpsParticipantResultWin {
		msg := HouseWinsMessage
		result.HouseMessage = &msg
	}
	return result, nil
}

func (d *DbRpsGameService) FindRpsGameWithParticipants(ctx context.Context, gameID uuid.UUID) (*RpsGameWithParticipants, error) {
	game, err := d.adapter.Gaming().FindRpsGame(ctx, &stores.RpsGameFilter{
		Ids: []uuid.UUID{gameID},
	})
	if err != nil {
		return nil, err
	}
	participants, err := d.adapter.Gaming().FindRpsParticipants(ctx, &stores.RpsParticipantFilter{
		RpsGameIds: []uuid.UUID{gameID},
	})
	if err != nil {
		return nil, err
	}

	// Batch-load all participant players in a single query.
	playerIDs := make([]uuid.UUID, 0, len(participants))
	for _, p := range participants {
		playerIDs = append(playerIDs, p.PlayerID)
	}
	var playerMap map[uuid.UUID]*models.Player
	if len(playerIDs) > 0 {
		players, err := d.adapter.Gaming().FindPlayers(ctx, &stores.PlayersFilter{
			Ids: playerIDs,
			PaginatedInput: repository.PaginatedInput{Page: 0, PerPage: 50},
		})
		if err != nil {
			return nil, err
		}
		playerMap = make(map[uuid.UUID]*models.Player, len(players))
		for _, p := range players {
			playerMap[p.ID] = p
		}
	}

	var requestingPlayer, invitedPlayer *models.RpsParticipant
	for _, p := range participants {
		p.Player = playerMap[p.PlayerID]
		if p.Type == models.RpsParticipantTypeHost {
			requestingPlayer = p
		}
		if p.Type == models.RpsParticipantTypeGuest {
			invitedPlayer = p
		}
	}
	return &RpsGameWithParticipants{
		RpsGame:               game,
		RequestingParticipant: requestingPlayer,
		InvitedParticipant:    invitedPlayer,
	}, nil
}
