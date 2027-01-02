package stores

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/database/repository"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/tools/security"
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
	GetTokenByValueTypeExpires(ctx context.Context, value string, tokenType models.TokenTypes, expires time.Time) (*models.Token, error)
	SaveToken(ctx context.Context, token *CreateTokenDTO) error
	// UseToken deletes the token and returns it, so that it works only once. It returns
	// ErrTokenNotFound if the token is unknown, expired, already used or of another type.
	UseToken(ctx context.Context, value string, tokenType models.TokenTypes) (*models.Token, error)
	// ExpireTokenBy makes the token with this ID expire at the given time, unless it already
	// expires sooner. It returns ErrTokenNotFound if the token was deleted.
	ExpireTokenBy(ctx context.Context, id uuid.UUID, at time.Time) error
	// DeleteRefreshTokens deletes every refresh token of the user.
	DeleteRefreshTokens(ctx context.Context, userID uuid.UUID) error
	// DeletePasswordResetTokens deletes every password reset token that was sent to the email.
	DeletePasswordResetTokens(ctx context.Context, email string) error
}

type DbTokenStore struct {
	db database.Dbx
}

// storedToken is what the database holds for a token. For a refresh token and the token in an
// email that is its hash, so Token.Token of a loaded one is the hash too. A plain SHA-256 is
// enough, because these tokens are random or keyed with a secret, and can't be guessed.
func storedToken(value string, tokenType models.TokenTypes) string {
	switch tokenType {
	case models.TokenTypesRefreshToken, models.TokenTypesVerificationToken, models.TokenTypesPasswordResetToken:
		return security.SHA256(value)
	default:
		return value
	}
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
				"_eq": storedToken(value, tokenType),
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

func (a *DbTokenStore) SaveToken(ctx context.Context, token *CreateTokenDTO) error {
	_, err := repository.Token.PostOne(ctx, a.db, &models.Token{
		Type:       models.TokenTypes(token.Type),
		Identifier: token.Identifier,
		Expires:    token.Expires,
		Token:      storedToken(token.Token, token.Type),
		UserID:     token.UserID,
		Otp:        token.Otp,
	})

	if err != nil {
		return fmt.Errorf("error at saving token: %w", err)
	}
	return nil
}

func (a *DbTokenStore) ExpireTokenBy(ctx context.Context, id uuid.UUID, at time.Time) error {
	updated, err := database.Exec(ctx, a.db, "UPDATE auth.tokens SET expires = LEAST(expires, $2) WHERE id = $1", id, at)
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

// UseToken implements DbTokenStoreInterface.
func (a *DbTokenStore) UseToken(ctx context.Context, value string, tokenType models.TokenTypes) (*models.Token, error) {
	// One statement, so that only one of two requests at the same time gets the token.
	token, err := database.QueryOne[*models.Token](ctx, a.db,
		"DELETE FROM auth.tokens WHERE token = $1 AND type = $2 AND expires >= $3 RETURNING *",
		storedToken(value, tokenType), tokenType, time.Now(),
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.ErrTokenNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("error at using token: %w", err)
	}
	return token, nil
}
