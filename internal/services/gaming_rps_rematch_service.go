package services

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/apierrors"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/notification"
	"github.com/tkahng/playground/internal/stores"
)

const RematchTTL = 45 * time.Second

type RematchRequestInput struct {
	OriginalGameID     uuid.UUID
	RequestingPlayerID uuid.UUID
	InvitedPlayerID    uuid.UUID
}

type RematchAcceptInput struct {
	RematchID       uuid.UUID
	InvitedPlayerID uuid.UUID
	HostMove        models.RpsParticipantMove
}


func (d *DbRpsGameService) RequestRematch(ctx context.Context, input *RematchRequestInput) (*models.RpsRematchRequest, error) {
	game, err := d.adapter.Gaming().FindRpsGame(ctx, &stores.RpsGameFilter{
		Ids: []uuid.UUID{input.OriginalGameID},
	})
	if err != nil {
		return nil, err
	}
	if game == nil {
		return nil, apierrors.NotFound("original game not found")
	}
	if game.Status != models.RpsGameStatusCompleted {
		return nil, apierrors.BadRequest("can only rematch a completed game")
	}

	// The duplicate check and the insert run inside a transaction so they are
	// atomic. The partial unique index on (original_game_id) WHERE status='pending'
	// is a DB-level backstop that survives any future refactors.
	var result *models.RpsRematchRequest
	txErr := d.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		existing, err := d.adapter.Gaming().FindRpsRematchRequest(txCtx, &stores.RpsRematchFilter{
			OriginalGameIDs: []uuid.UUID{input.OriginalGameID},
			Statuses:        []models.RpsRematchStatus{models.RpsRematchStatusPending},
		})
		if err != nil {
			return err
		}
		if existing != nil {
			return apierrors.Conflict("a pending rematch request already exists for this game")
		}
		result, err = d.adapter.Gaming().CreateRpsRematchRequest(txCtx, &models.RpsRematchRequest{
			OriginalGameID:     input.OriginalGameID,
			RequestingPlayerID: input.RequestingPlayerID,
			InvitedPlayerID:    input.InvitedPlayerID,
			Status:             models.RpsRematchStatusPending,
			ExpiresAt:          time.Now().UTC().Add(RematchTTL),
		})
		return err
	})
	if txErr != nil {
		return nil, txErr
	}
	return result, nil
}

// lockPendingRematch locks a request that the invited player wants to answer. Accepting, declining
// and expiring all lock it first and check that it is pending, so that only one of them succeeds.
func (d *DbRpsGameService) lockPendingRematch(txCtx context.Context, rematchID, invitedPlayerID uuid.UUID) (*models.RpsRematchRequest, error) {
	rematch, err := d.adapter.Gaming().FindRpsRematchRequestForUpdate(txCtx, rematchID)
	if err != nil {
		return nil, err
	}
	if rematch == nil {
		return nil, apierrors.NotFound("rematch request not found")
	}
	if rematch.InvitedPlayerID != invitedPlayerID {
		return nil, apierrors.Forbidden("not the invited player")
	}
	if rematch.Status != models.RpsRematchStatusPending {
		return nil, apierrors.BadRequest(fmt.Sprintf("rematch is already %s", rematch.Status))
	}
	return rematch, nil
}

func (d *DbRpsGameService) AcceptRematch(ctx context.Context, input *RematchAcceptInput) (*models.RpsRematchRequest, error) {
	// All writes (create game, create participants, update rematch) must be
	// atomic: if participants fail to create, the game row must not survive.
	var updated *models.RpsRematchRequest
	expired := false
	txErr := d.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		rematch, err := d.lockPendingRematch(txCtx, input.RematchID, input.InvitedPlayerID)
		if err != nil {
			return err
		}
		if time.Now().UTC().After(rematch.ExpiresAt) {
			// Save this, and refuse after the transaction. An error here would undo it.
			expired = true
			rematch.Status = models.RpsRematchStatusExpired
			updated, err = d.adapter.Gaming().UpdateRpsRematchRequest(txCtx, rematch)
			return err
		}
		if err := d.reservePlayers(txCtx, input.InvitedPlayerID, rematch.RequestingPlayerID); err != nil {
			return err
		}

		newGame, err := d.adapter.Gaming().CreateRpsGame(txCtx, &models.RpsGame{
			ExpiresAt: time.Now().UTC().Add(time.Duration(GameDurationSeconds) * time.Second),
			Status:    models.RpsGameStatusPending,
		})
		if err != nil {
			return fmt.Errorf("create rematch game: %w", err)
		}

		_, err = d.adapter.Gaming().CreateRpsParticipants(txCtx, []*models.RpsParticipant{
			{
				PlayerID: input.InvitedPlayerID,
				Move:     input.HostMove, // accepting player's move — submitted now
				GameID:   newGame.ID,
				Result:   models.RpsParticipantResultTie,
				Status:   models.RpsParticipantStatusCompleted,
				Type:     models.RpsParticipantTypeHost,
			},
			{
				PlayerID: rematch.RequestingPlayerID,
				Move:     models.RpsParticipantMoveRock, // placeholder; overwritten by submit-move
				GameID:   newGame.ID,
				Result:   models.RpsParticipantResultTie,
				Status:   models.RpsParticipantStatusPending,
				Type:     models.RpsParticipantTypeGuest,
			},
		})
		if err != nil {
			return fmt.Errorf("create rematch participants: %w", err)
		}

		rematch.Status = models.RpsRematchStatusAccepted
		rematch.NewGameID = &newGame.ID
		updated, err = d.adapter.Gaming().UpdateRpsRematchRequest(txCtx, rematch)
		if err != nil {
			return fmt.Errorf("update rematch status: %w", err)
		}
		return nil
	})
	if txErr != nil {
		return nil, txErr
	}
	if expired {
		d.notifyRematchExpired(ctx, updated)
		return nil, apierrors.Gone("rematch request has expired")
	}
	return updated, nil
}

func (d *DbRpsGameService) DeclineRematch(ctx context.Context, rematchID uuid.UUID, invitedPlayerID uuid.UUID) (*models.RpsRematchRequest, error) {
	var declined *models.RpsRematchRequest
	err := d.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		rematch, err := d.lockPendingRematch(txCtx, rematchID, invitedPlayerID)
		if err != nil {
			return err
		}
		rematch.Status = models.RpsRematchStatusDeclined
		declined, err = d.adapter.Gaming().UpdateRpsRematchRequest(txCtx, rematch)
		return err
	})
	if err != nil {
		return nil, err
	}
	return declined, nil
}

func (d *DbRpsGameService) ExpireRematches(ctx context.Context) (int, error) {
	overdue, err := d.adapter.Gaming().FindExpiredPendingRpsRematches(ctx)
	if err != nil {
		return 0, fmt.Errorf("find expired rematches: %w", err)
	}
	count := 0
	var errs []error
	for _, r := range overdue {
		expired := false
		err := d.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
			locked, err := d.adapter.Gaming().FindRpsRematchRequestForUpdate(txCtx, r.ID)
			if err != nil {
				return err
			}
			if locked == nil || locked.Status != models.RpsRematchStatusPending {
				return nil // answered in the meantime
			}
			locked.Status = models.RpsRematchStatusExpired
			_, err = d.adapter.Gaming().UpdateRpsRematchRequest(txCtx, locked)
			expired = err == nil
			return err
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("expire rematch %s: %w", r.ID, err))
			continue
		}
		if expired {
			count++
			d.notifyRematchExpired(ctx, r)
		}
	}
	return count, errors.Join(errs...)
}

func (d *DbRpsGameService) notifyRematchExpired(ctx context.Context, rematch *models.RpsRematchRequest) {
	payload := notification.NewNotificationPayload(
		"Rematch expired",
		"The rematch request wasn't answered in time",
		notification.RpsRematchExpiredData{
			RematchRequestID: rematch.ID,
			OriginalGameID:   rematch.OriginalGameID,
		},
	)
	d.notifyPlayers(ctx, payload.Data.Kind(), payload, rematch.RequestingPlayerID, rematch.InvitedPlayerID)
}
