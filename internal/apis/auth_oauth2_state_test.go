package apis_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/apis"
	"github.com/tkahng/playground/internal/auth"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/services"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
)

// Google and GitHub send people back with the state that the app gave them. Each state is for
// one sign-in, so only one of two requests at the same time may use it.
func TestVerifyStateToken_AtTheSameTime(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	// A clone, because the two requests need their own connections.
	testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
		testApi := apis.SetupApi(t, ctx, db)
		authService := testApi.App.Auth()

		// The state of a sign-in that just started, encrypted as in the provider's address.
		signed, err := authService.CreateAndPersistStateToken(ctx, &auth.ProviderStatePayload{
			Type:     models.TokenTypesStateToken,
			Provider: models.ProvidersGithub,
			Token:    "state",
		})
		require.NoError(t, err)
		state, err := services.NewCrypto(testApi.Cfg.EncryptionKey).Encrypt([]byte(signed))
		require.NoError(t, err)

		// The first request uses the state in a transaction, which ends only once the second
		// request is waiting for it.
		second := make(chan error, 1)
		require.NoError(t, testApi.App.Adapter().RunInTxCtx(ctx, func(txCtx context.Context) error {
			claims, err := authService.VerifyStateToken(txCtx, state)
			if err != nil {
				return err
			}
			assert.Equal(t, models.ProvidersGithub, claims.Provider)
			go func() {
				_, err := authService.VerifyStateToken(ctx, state)
				second <- err
			}()
			assert.True(t, testdb.WaitUntilBlocked(t, db, 1), "the second request waits")
			return nil
		}))

		assert.ErrorIs(t, <-second, shared.ErrTokenNotFound)
	})
}
