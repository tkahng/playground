package token

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/apierrors"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/tools/security"
)

type TokenService interface {
	GenerateToken(ctx context.Context, options *GenerateTokenOptions) (string, error)
	// ValidateToken uses up a valid token and returns the email it belongs to. Any other
	// token returns ErrTokenNotFound.
	ValidateToken(ctx context.Context, options *ValidateTokenOptions) (string, error)
	CheckToken(ctx context.Context, token string, tokenType models.TokenTypes) error
}

type TokenServiceImpl struct {
	opts  *conf.EnvConfig
	store stores.DbTokenStoreInterface
}

// CheckToken implements TokenService.
func (t *TokenServiceImpl) CheckToken(ctx context.Context, token string, tokenType models.TokenTypes) error {
	_, err := t.store.GetTokenByValueTypeExpires(ctx, token, tokenType, time.Now())
	return err
}

// emailToken is the token in an emailed link, made from the code otp. Only the verification email
// also shows the code. Only the server can make the token, because it is keyed with the secret.
// The type comes first, so that it differs for each purpose and is never the signature of a JWT,
// which uses the same secret.
func (t *TokenServiceImpl) emailToken(tokenType models.TokenTypes, email, otp string) string {
	return security.HS256(fmt.Sprintf("%s:%s:%s", tokenType, email, otp), t.opts.VerificationToken.Secret)
}

type ValidateTokenOptions struct {
	Email string
	Otp   string
	Token string
	Type  models.TokenTypes
}

// ValidateToken implements TokenService.
func (t *TokenServiceImpl) ValidateToken(ctx context.Context, options *ValidateTokenOptions) (string, error) {
	var tokenToValidate string
	if options.Otp != "" && options.Email != "" {
		tokenToValidate = t.emailToken(options.Type, options.Email, options.Otp)
	} else {
		tokenToValidate = options.Token
	}
	if tokenToValidate == "" {
		return "", apierrors.BadRequest("token to validate is empty")
	}
	dbtoken, err := t.store.UseToken(ctx, tokenToValidate, options.Type)
	if err != nil {
		return "", err
	}
	return dbtoken.Identifier, nil
}

type GenerateTokenOptions struct {
	Email string
	// UserID is needed for refresh tokens. The others are found by email.
	UserID *uuid.UUID
	Otp    string
	Type   models.TokenTypes
}

func (t *TokenServiceImpl) GenerateToken(ctx context.Context, options *GenerateTokenOptions) (string, error) {
	var token string

	if options.Otp != "" {
		token = t.emailToken(options.Type, options.Email, options.Otp)
	} else {
		token = security.GenerateTokenKey()
	}
	var opt conf.TokenOption
	switch options.Type {
	case models.TokenTypesVerificationToken:
		opt = t.opts.VerificationToken
	case models.TokenTypesPasswordResetToken:
		opt = t.opts.PasswordResetToken
	case models.TokenTypesRefreshToken:
		opt = t.opts.RefreshToken
	default:
		return "", fmt.Errorf("invalid email type %v", options.Type)
	}
	expiry := opt.Duration
	err := t.store.SaveToken(ctx, &stores.CreateTokenDTO{
		Type:       options.Type,
		Token:      token,
		Identifier: options.Email,
		UserID:     options.UserID,
		Expires:    time.Now().UTC().Add(time.Duration(expiry) * time.Second),
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

func NewTokenService(opts *conf.EnvConfig, store stores.DbTokenStoreInterface) TokenService {
	return &TokenServiceImpl{
		opts:  opts,
		store: store,
	}
}

var _ TokenService = (*TokenServiceImpl)(nil)
