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
	ErrCredentialsIncorrect    = apierrors.Unauthorized("email or password is incorrect")
	ErrAccountProviderConflict = apierrors.Conflict("there is already an account with this provider")
)
