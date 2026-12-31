package token_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/conf"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/token"
)

func TestTokenServiceImpl_GenerateToken(t *testing.T) {
	t.Parallel()
	t.Run("Test success generate and validate token", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			cfg := conf.ZeroEnvConfig()
			store := stores.NewPostgresTokenStore(db)
			tokenService := token.NewTokenService(cfg, store)
			email := "admin@k2dv.io"
			token1, err := tokenService.GenerateToken(ctx, &token.GenerateTokenOptions{
				Email: email,
				Type:  models.TokenTypesVerificationToken,
			})
			if err != nil {
				t.Fatal(err)
			}
			if token1 == "" {
				t.Fatal("token is empty")
			}
			value, err := tokenService.ValidateToken(ctx, &token.ValidateTokenOptions{
				Token: token1,
				Type:  models.TokenTypesVerificationToken,
			})
			if err != nil {
				t.Fatal(err)
			}
			if value != email {
				t.Fatalf("expected %s, got %s", email, value)
			}
		})
	})
	t.Run("Test success generate and validate token", func(t *testing.T) {
		testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
			cfg := conf.ZeroEnvConfig()
			cfg.AuthOptions.VerificationToken.Duration = 1
			store := stores.NewPostgresTokenStore(db)
			tokenService := token.NewTokenService(cfg, store)
			email := "admin@k2dv.io"
			token1, err := tokenService.GenerateToken(ctx, &token.GenerateTokenOptions{
				Email: email,
				Type:  models.TokenTypesVerificationToken,
			})
			if err != nil {
				t.Fatal(err)
			}
			if token1 == "" {
				t.Fatal("token is empty")
			}
			require.Eventually(t, func() bool {
				_, err := tokenService.ValidateToken(ctx, &token.ValidateTokenOptions{
					Token: token1,
					Type:  models.TokenTypesVerificationToken,
				})
				return err != nil
			}, 3*time.Second, 50*time.Millisecond)
		})
	})
}

// Two requests can arrive with the same token, for example after a double click. Only one may
// use it. The second waits for the first, because the first can still fail.
func TestTokenService_ValidateToken_AtTheSameTime(t *testing.T) {
	t.Parallel()
	errFailed := errors.New("failed after the token was used")
	tests := []struct {
		name string
		// first is how the request that got the token ends.
		first error
		// second is what the request that waited gets.
		second error
	}{
		{name: "the first succeeds, so the token is used up", first: nil, second: shared.ErrTokenNotFound},
		{name: "the first fails, so the token still works", first: errFailed, second: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			// A clone, because the two requests need their own connections.
			testdb.WithClone(t, func(ctx context.Context, db database.Dbx) {
				tokenService := token.NewTokenService(conf.ZeroEnvConfig(), stores.NewPostgresTokenStore(db))
				value, err := tokenService.GenerateToken(ctx, &token.GenerateTokenOptions{
					Email: "user@example.com",
					Type:  models.TokenTypesVerificationToken,
				})
				require.NoError(t, err)
				options := &token.ValidateTokenOptions{Token: value, Type: models.TokenTypesVerificationToken}

				// The first request uses the token in a transaction, which ends only once the
				// second request is waiting for it.
				second := make(chan error, 1)
				err = db.RunInTxCtx(ctx, func(txCtx context.Context) error {
					if _, err := tokenService.ValidateToken(txCtx, options); err != nil {
						return err
					}
					go func() {
						_, err := tokenService.ValidateToken(ctx, options)
						second <- err
					}()
					assert.True(t, testdb.WaitUntilBlocked(t, db, 1), "the second request waits")
					return tt.first
				})
				require.ErrorIs(t, err, tt.first)

				assert.ErrorIs(t, <-second, tt.second)
			})
		})
	}
}
