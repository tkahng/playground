package stores

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/database/repository"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/shared"
)

type CreateTokenDTO struct {
	Type       models.TokenTypes `db:"type" json:"type"`
	Identifier string            `db:"identifier" json:"identifier"`
	Expires    time.Time         `db:"expires" json:"expires"`
	Token      string            `db:"token" json:"token"`
	ID         *uuid.UUID        `db:"id" json:"id"`
	UserID     *uuid.UUID        `db:"user_id" json:"user_id"`
	Otp        *string           `db:"otp" json:"otp"`
}

type DbTokenStoreInterface interface {
	GetToken(ctx context.Context, token string) (*models.Token, error)
	GetTokenByValueTypeExpires(ctx context.Context, value string, tokenType models.TokenTypes, expires time.Time) (*models.Token, error)
	SaveToken(ctx context.Context, token *CreateTokenDTO) error
	DeleteToken(ctx context.Context, token string) error
	// ExpireTokenBy makes the token expire at the given time, unless it already expires sooner.
	// It returns ErrTokenNotFound if the token was deleted.
	ExpireTokenBy(ctx context.Context, token string, at time.Time) error
	// DeleteRefreshTokens deletes every refresh token of the user.
	DeleteRefreshTokens(ctx context.Context, userID uuid.UUID) error
	// DeletePasswordResetTokens deletes every password reset token that was sent to the email.
	DeletePasswordResetTokens(ctx context.Context, email string) error
}

type DbTokenStore struct {
	db database.Dbx
}

// GetTokenByValueTypeExpires implements DbTokenStoreInterface.
func (p *DbTokenStore) GetTokenByValueTypeExpires(ctx context.Context, value string, tokenType models.TokenTypes, expires time.Time) (*models.Token, error) {
	res, err := repository.Token.GetOne(ctx,
		p.db,
		&map[string]any{
			"type": map[string]any{
				"_eq": tokenType,
			},
			"token": map[string]any{
				"_eq": value,
			},
			"expires": map[string]any{
				"_gte": expires,
			},
		})
	if err != nil {
		return nil, fmt.Errorf("error at getting token: %w", err)
	}
	if res == nil {
		return nil, shared.ErrTokenNotFound
	}
	return res, nil
}

var _ DbTokenStoreInterface = (*DbTokenStore)(nil)

func NewPostgresTokenStore(db database.Dbx) *DbTokenStore {
	return &DbTokenStore{
		db: db,
	}
}
func (p *DbTokenStore) WithTx(tx database.Dbx) *DbTokenStore {
	return &DbTokenStore{
		db: tx,
	}
}

func (a *DbTokenStore) GetToken(ctx context.Context, token string) (*models.Token, error) {
	res, err := repository.Token.GetOne(ctx,
		a.db,
		&map[string]any{
			"token": map[string]any{
				"_eq": token,
			},
		})
	if err != nil {
		return nil, fmt.Errorf("error at getting token: %w", err)
	}
	if res == nil {
		return nil, shared.ErrTokenNotFound
	}
	if res.Expires.Before(time.Now()) {
		return nil, shared.ErrTokenExpired
	}
	return res, nil
}

func (a *DbTokenStore) SaveToken(ctx context.Context, token *CreateTokenDTO) error {
	_, err := repository.Token.PostOne(ctx, a.db, &models.Token{
		Type:       models.TokenTypes(token.Type),
		Identifier: token.Identifier,
		Expires:    token.Expires,
		Token:      token.Token,
		UserID:     token.UserID,
		Otp:        token.Otp,
	})

	if err != nil {
		return fmt.Errorf("error at saving token: %w", err)
	}
	return nil
}

func (a *DbTokenStore) ExpireTokenBy(ctx context.Context, token string, at time.Time) error {
	updated, err := database.Exec(ctx, a.db, "UPDATE auth.tokens SET expires = LEAST(expires, $2) WHERE token = $1", token, at)
	if err != nil {
		return fmt.Errorf("error at expiring token: %w", err)
	}
	if updated == 0 {
		return shared.ErrTokenNotFound
	}
	return nil
}

func (a *DbTokenStore) DeleteRefreshTokens(ctx context.Context, userID uuid.UUID) error {
	_, err := repository.Token.Delete(ctx, a.db, &map[string]any{
		"type":    map[string]any{"_eq": models.TokenTypesRefreshToken},
		"user_id": map[string]any{"_eq": userID},
	})
	if err != nil {
		return fmt.Errorf("error at deleting refresh tokens: %w", err)
	}
	return nil
}

func (a *DbTokenStore) DeletePasswordResetTokens(ctx context.Context, email string) error {
	_, err := repository.Token.Delete(ctx, a.db, &map[string]any{
		"type":       map[string]any{"_eq": models.TokenTypesPasswordResetToken},
		"identifier": map[string]any{"_eq": email},
	})
	if err != nil {
		return fmt.Errorf("error at deleting password reset tokens: %w", err)
	}
	return nil
}

func (a *DbTokenStore) DeleteToken(ctx context.Context, token string) error {
	_, err := repository.Token.Delete(ctx, a.db, &map[string]any{
		"token": map[string]any{
			"_eq": token,
		},
	})
	if err != nil {
		return fmt.Errorf("error at deleting token: %w", err)
	}
	return nil
}
