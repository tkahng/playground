package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/tkahng/playground/internal/apierrors"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/token"
	"github.com/tkahng/playground/internal/tools/mailer"
	"github.com/tkahng/playground/internal/workers"
)

type PasswordManager interface {
	// ConfirmPasswordReset finalizes the password reset process by providing a valid token and a new password.
	// It ends all sessions of the user.
	ConfirmPasswordReset(ctx context.Context, token, password string) error
	// CheckPasswordResetToken checks if the token is valid
	CheckPasswordResetToken(ctx context.Context, token string) error
	// RequestPasswordReset sends a password reset email if the address has an account with a
	// password, and isn't the super user's. Otherwise it does nothing and returns no error.
	RequestPasswordReset(ctx context.Context, email string) error
	// UpdatePassword updates user's password given that the current password is provided correctly.
	// It ends the user's sessions, and returns the tokens of a new one for the current device.
	UpdatePassword(ctx context.Context, userId uuid.UUID, oldPassword, newPassword string) (*models.UserInfoTokens, error)
	// SetPassword replaces the user's password, ends all their sessions and cancels their reset links
	SetPassword(ctx context.Context, userId uuid.UUID, password string) error
}

func (a *AuthServiceImpl) ConfirmPasswordReset(ctx context.Context, token1 string, password string) error {
	if token1 == "" {
		return apierrors.BadRequest("token to validate is empty")
	}
	resetToken, err := a.adapter.Token().GetTokenByValueTypeExpires(ctx, token1, models.TokenTypesPasswordResetToken, time.Now())
	if err != nil {
		return fmt.Errorf("error getting token: %w", err)
	}

	user, err := a.adapter.User().FindUser(
		ctx,
		&stores.UserFilter{
			Emails: []string{resetToken.Identifier},
		},
	)
	if err != nil {
		return fmt.Errorf("error getting user by email: %w", err)
	}
	if user == nil {
		return fmt.Errorf("user not found")
	}

	return a.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		// Every password change locks the user before it deletes tokens. After waiting for one,
		// ValidateToken doesn't find the token.
		locked, err := a.adapter.User().FindUserByIDForUpdate(txCtx, user.ID)
		if err != nil {
			return fmt.Errorf("error locking user: %w", err)
		}
		// The user was deleted or got another email in the meantime.
		if locked == nil || locked.Email != resetToken.Identifier {
			return shared.ErrTokenNotFound
		}
		if _, err := a.token.ValidateToken(txCtx, &token.ValidateTokenOptions{
			Token: token1,
			Type:  models.TokenTypesPasswordResetToken,
		}); err != nil {
			return fmt.Errorf("error getting token: %w", err)
		}

		account, err := a.adapter.UserAccount().FindUserAccount(txCtx, &stores.UserAccountFilter{
			UserIds:   []uuid.UUID{user.ID},
			Providers: []models.Providers{models.ProvidersCredentials},
		})
		if err != nil {
			return fmt.Errorf("error getting user account: %w", err)
		}
		if account == nil {
			return fmt.Errorf("user account not found")
		}
		if account.Password == nil {
			return fmt.Errorf("user account %s does not have password", account.ID)
		}
		return a.SetPassword(txCtx, user.ID, password)
	})
}

func (a *AuthServiceImpl) CheckPasswordResetToken(ctx context.Context, token string) error {
	return a.token.CheckToken(ctx, token, models.TokenTypesPasswordResetToken)
}

func (a *AuthServiceImpl) RequestPasswordReset(ctx context.Context, email string) error {
	user, err := a.adapter.User().FindUser(
		ctx,
		&stores.UserFilter{
			Emails: []string{email},
		},
	)
	if err != nil {
		return fmt.Errorf("error getting user by email: %w", err)
	}
	// The super user can't reset the password by email.
	if user == nil || user.Email == shared.SuperUserEmail {
		return nil
	}
	account, err := a.adapter.UserAccount().FindUserAccount(ctx, &stores.UserAccountFilter{
		UserIds:   []uuid.UUID{user.ID},
		Providers: []models.Providers{models.ProvidersCredentials},
	})
	if err != nil {
		return fmt.Errorf("error getting user account: %w", err)
	}
	if account == nil || account.Password == nil {
		return nil
	}
	err = a.job.EnqueueOtpMailJob(ctx, &workers.OtpEmailJobArgs{
		UserID: user.ID,
		Type:   mailer.EmailTypeConfirmPasswordReset,
	})
	if err != nil {
		return fmt.Errorf("error sending password reset email: %w", err)
	}
	return nil
}

func (a *AuthServiceImpl) UpdatePassword(ctx context.Context, userId uuid.UUID, oldPassword string, newPassword string) (*models.UserInfoTokens, error) {
	var tokens *models.UserInfoTokens
	err := a.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		// Locked before the password is checked, so that it can't change in between.
		user, err := a.adapter.User().FindUserByIDForUpdate(txCtx, userId)
		if err != nil {
			return fmt.Errorf("error locking user: %w", err)
		}
		if user == nil {
			return shared.ErrUserNotFound
		}
		account, err := a.adapter.UserAccount().FindUserAccount(txCtx, &stores.UserAccountFilter{
			UserIds:   []uuid.UUID{userId},
			Providers: []models.Providers{models.ProvidersCredentials},
		})
		if err != nil {
			return err
		}
		if account == nil {
			return fmt.Errorf("user account not found")
		}
		if account.Password == nil {
			return fmt.Errorf("user account does not have password")
		}
		if match, err := a.hash.Verify(oldPassword, *account.Password); err != nil {
			return fmt.Errorf("error at comparing password: %w", err)
		} else if !match {
			return apierrors.BadRequest("password is incorrect")
		}
		if err := a.SetPassword(txCtx, userId, newPassword); err != nil {
			return err
		}
		tokens, err = a.GenerateAuthTokens(txCtx, user.Email)
		return err
	})
	if err != nil {
		return nil, err
	}
	return tokens, nil
}

func (a *AuthServiceImpl) SetPassword(ctx context.Context, userId uuid.UUID, password string) error {
	return a.adapter.RunInTxCtx(ctx, func(txCtx context.Context) error {
		// A renewal or sign-in locks the user too. After waiting for it, its new token is deleted
		// as well.
		user, err := a.adapter.User().FindUserByIDForUpdate(txCtx, userId)
		if err != nil {
			return fmt.Errorf("error locking user: %w", err)
		}
		if user == nil {
			return shared.ErrUserNotFound
		}
		if err := a.adapter.UserAccount().UpdateUserPassword(txCtx, userId, password); err != nil {
			return err
		}
		if err := a.adapter.Token().DeleteRefreshTokens(txCtx, userId); err != nil {
			return err
		}
		return a.adapter.Token().DeletePasswordResetTokens(txCtx, user.Email)
	})
}
