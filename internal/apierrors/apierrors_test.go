package apierrors_test

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apierrors"
	"github.com/tkahng/playground/internal/shared"
)

func TestAppError_WithCause(t *testing.T) {
	cause := errors.New("duplicate key")
	err := apierrors.Conflict("slug is taken").WithCause(cause)
	assert.Equal(t, http.StatusConflict, err.GetStatus())
	assert.Equal(t, "slug is taken", err.Error())
	assert.ErrorIs(t, err, cause)
}

func TestAppError_WithCauseCopies(t *testing.T) {
	base := apierrors.NotFound("user not found")
	withCause := base.WithCause(errors.New("no rows"))
	assert.NoError(t, errors.Unwrap(base), "the original keeps no cause")
	assert.NotSame(t, base, withCause)
	assert.Equal(t, base.Error(), withCause.Error())
}

func TestSharedErrors_MatchWhenWrapped(t *testing.T) {
	err := fmt.Errorf("sign in: %w", shared.ErrUserNotFound)
	assert.ErrorIs(t, err, shared.ErrUserNotFound)
	var appErr *apierrors.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, http.StatusNotFound, appErr.GetStatus())
}
