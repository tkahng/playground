package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/apierrors"
	"github.com/tkahng/playground/internal/auth/oauth"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/token"
	"github.com/tkahng/playground/internal/tools/mailer"
	"github.com/tkahng/playground/internal/tools/security"
	"github.com/tkahng/playground/internal/workers"
)

type AuthService interface {
	CredentialsAuthenticator
	PasswordManager
	Oauth2Authenticator

	VerifyAccessToken(ctx context.Context, token string) (*models.UserInfo, error)
	RefreshToken(ctx context.Context, refreshToken string) (*models.UserInfoTokens, error)

	SendEmailVerification(ctx context.Context, email string) error
	ValidateEmailVerification(ctx context.Context, code string) error

	// GenerateAuthTokens
	GenerateAuthTokens(ctx context.Context, email string) (*models.UserInfoTokens, error)
}

type (
	Encrypter interface {
		Encrypt(data []byte) (string, error)
		Decrypt(cipherText string) ([]byte, error)
	}

	HashService interface {
		Hash(input string) (string, error)
		Verify(value, hash string) (match bool, err error)
	}
	JwtService interface {
		ParseToken(token string, config conf.TokenOption, data any) error
		CreateJwtToken(payload jwt.Claims, signingKey string) (string, error)
	}
	JobService interface {
		EnqueueOtpMailJob(ctx context.Context, args *workers.OtpEmailJobArgs) error
		EnqueueCustomerJob(ctx context.Context, args *workers.CustomerJobArgs) error
	}
)

func NewAuthService(
	config *conf.EnvConfig,
	logger *slog.Logger,
	adapter stores.StorageAdapterInterface,
	hash HashService,
	jwt JwtService,
	token token.TokenService,
	job JobService,
	encrypter Encrypter,
) AuthService {
	oauth.OAuth2ConfigFromEnv(*config)
	// Made here and not saved in the code, so that it has the settings that new passwords get.
	placeholderHash, err := hash.Hash(security.RandomString(20))
	if err != nil {
		panic(fmt.Errorf("error hashing placeholder password: %w", err))
	}
	return &AuthServiceImpl{
		config:    config,
		adapter:   adapter,
		hash:      hash,
		jwt:       jwt,
		token:     token,
		job:       job,
		logger:    logger,
		encrypter: encrypter,

		placeholderHash: placeholderHash,
	}
}

type AuthServiceImpl struct {
	config    *conf.EnvConfig
	adapter   stores.StorageAdapterInterface
	hash      HashService
	jwt       JwtService
	token     token.TokenService
	job       JobService
	logger    *slog.Logger
	encrypter Encrypter

	// placeholderHash is what a sign-in checks the password against when there is no saved one.
	placeholderHash string
}

var _ AuthService = (*AuthServiceImpl)(nil)

// SendEmailVerification implements AuthService.
func (a *AuthServiceImpl) SendEmailVerification(ctx context.Context, email string) error {
	user, err := a.adapter.User().FindUser(ctx, &stores.UserFilter{
		Emails: []string{email},
	})
	if err != nil {
		return err
	}
	if user == nil {
		return shared.ErrUserNotFound
	}
	err = a.job.EnqueueOtpMailJob(ctx, &workers.OtpEmailJobArgs{
		UserID: user.ID,
		Type:   mailer.EmailTypeVerify,
	})
	if err != nil {
		return err
	}
	return nil
}

// ValidateEmailVerification implements AuthService.
func (a *AuthServiceImpl) ValidateEmailVerification(ctx context.Context, code string) error {
	email, err := a.token.ValidateToken(ctx, &token.ValidateTokenOptions{
		Token: code,
		Type:  models.TokenTypesVerificationToken,
	})
	if err != nil {
		return err
	}
	user, err := a.adapter.User().FindUser(ctx, &stores.UserFilter{
		Emails: []string{email},
	})
	if err != nil {
		return err
	}
	if user == nil {
		return shared.ErrUserNotFound
	}
	if user.EmailVerifiedAt != nil {
		return apierrors.Conflict("user email already verified")
	}
	now := time.Now()
	user.EmailVerifiedAt = &now
	err = a.adapter.User().UpdateUser(ctx, user)
	if err != nil {
		return err
	}
	return nil
}

type authenticationClaims struct {
	jwt.RegisteredClaims
	Type models.TokenTypes `json:"type"`
	authenticationPayload
}

type authenticationPayload struct {
	UserId      uuid.UUID `json:"user_id"`
	Email       string    `json:"email"`
	Roles       []string  `json:"roles"`
	Permissions []string  `json:"permissions"`
}

// GenerateAuthTokens implements AuthService.
func (a *AuthServiceImpl) GenerateAuthTokens(ctx context.Context, email string) (*models.UserInfoTokens, error) {
	userInfo, err := a.adapter.User().GetUserInfo(ctx, email)
	if err != nil {
		return nil, err
	}
	opts := a.config.AuthOptions

	authToken, err := func() (string, error) {
		claims := authenticationClaims{
			Type: models.TokenTypesAccessToken,
			RegisteredClaims: jwt.RegisteredClaims{
				ExpiresAt: opts.AccessToken.ExpiresAt(),
			},
			authenticationPayload: authenticationPayload{
				UserId:      userInfo.User.ID,
				Email:       userInfo.User.Email,
				Roles:       userInfo.Roles,
				Permissions: userInfo.Permissions,
			},
		}
		token, err := a.jwt.CreateJwtToken(claims, opts.AccessToken.Secret)
		if err != nil {
			return token, err
		}
		return token, nil
	}()
	if err != nil {
		return nil, err
	}

	refreshToken, err := a.token.GenerateToken(ctx, &token.GenerateTokenOptions{
		Email:  userInfo.User.Email,
		UserID: &userInfo.User.ID,
		Type:   models.TokenTypesRefreshToken,
	})
	if err != nil {
		return nil, err
	}

	return &models.UserInfoTokens{
		UserInfo: *userInfo,
		Tokens: models.TokenDto{
			AccessToken:  authToken,
			RefreshToken: refreshToken,
			ExpiresIn:    opts.AccessToken.Duration,
			TokenType:    "Bearer",
		},
	}, nil
}

func (a *AuthServiceImpl) VerifyAccessToken(ctx context.Context, token string) (*models.UserInfo, error) {
	opts := a.config.AuthOptions
	var claims authenticationClaims
	err := a.jwt.ParseToken(token, opts.AccessToken, &claims)
	if err != nil {
		return nil, fmt.Errorf("error verifying access token: %w", err)
	}
	userInfo, err := a.adapter.User().GetUserInfo(ctx, claims.Email)
	if err != nil {
		return nil, err
	}
	// The email can belong to another user by now.
	if userInfo.User.ID != claims.UserId {
		return nil, apierrors.NotFound("user not found")
	}
	return userInfo, nil
}

// replacedTokenLifetime is how long a refresh token still works after it was replaced. A page
// can close before it saves the new token, and two tabs can renew at the same time.
const replacedTokenLifetime = 30 * time.Second

// RefreshToken implements AuthService. It returns 401 only when the session is over, because
// the UI then signs the user out.
func (a *AuthServiceImpl) RefreshToken(ctx context.Context, refreshToken string) (*models.UserInfoTokens, error) {
	current, err := a.adapter.Token().GetTokenByValueTypeExpires(ctx, refreshToken, models.TokenTypesRefreshToken, time.Now())
	if errors.Is(err, shared.ErrTokenNotFound) {
		return nil, apierrors.Unauthorized("Invalid refresh token")
	}
	if err != nil {
		return nil, fmt.Errorf("load refresh token: %w", err)
	}
	if current.UserID == nil {
		return nil, apierrors.Unauthorized("Invalid refresh token")
	}
	var claims *models.UserInfoTokens
	err = a.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		// A new password or email locks the user too, and deletes this token. After waiting for
		// that, ExpireTokenBy doesn't find the token, and the new one is rolled back.
		user, err := a.adapter.User().FindUserByIDForUpdate(txCtx, *current.UserID)
		if err != nil {
			return fmt.Errorf("lock user of refresh token: %w", err)
		}
		// The user was deleted in the meantime, and the token with them.
		if user == nil {
			return shared.ErrTokenNotFound
		}
		claims, err = a.GenerateAuthTokens(txCtx, user.Email)
		if err != nil {
			return err
		}
		return a.adapter.Token().ExpireTokenBy(txCtx, current.ID, time.Now().Add(replacedTokenLifetime))
	})
	if errors.Is(err, shared.ErrTokenNotFound) {
		return nil, apierrors.Unauthorized("Invalid refresh token")
	}
	if err != nil {
		return nil, err
	}
	return claims, nil
}
