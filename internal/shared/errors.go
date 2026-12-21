package shared

import (
	"github.com/tkahng/playground/internal/apierrors"
)

var (
	ErrUserInfoNotFound        = apierrors.Unauthorized("you are not signed in")
	ErrUserNotFound            = apierrors.NotFound("user not found")
	ErrUserExists              = apierrors.Conflict("user already exists")
	ErrInvalidToken            = apierrors.Unauthorized("invalid token")
	ErrTokenExpired            = apierrors.Unauthorized("token expired")
	ErrTokenNotFound           = apierrors.NotFound("token not found")
	ErrPasswordIncorrect       = apierrors.Unauthorized("password is incorrect")
	ErrAccountNotFound         = apierrors.NotFound("account not found")
	ErrAccountProviderConflict = apierrors.Conflict("there is already an account with this provider")
)
