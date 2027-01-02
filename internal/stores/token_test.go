package stores_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/database"
	"github.com/tkahng/playground/internal/models"
	"github.com/tkahng/playground/internal/shared"
	"github.com/tkahng/playground/internal/stores"
	"github.com/tkahng/playground/internal/test"
	"github.com/tkahng/playground/internal/testdb"
	"github.com/tkahng/playground/internal/tools/security"
)

// Links in emails, codes and social sign-ins depend on tokens that work once, for one purpose
// and for a limited time.
func TestDbTokenStore_UseToken(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		store := stores.NewPostgresTokenStore(db)

		// One token that works, one that has expired and one that nothing may use up.
		for value, expires := range map[string]time.Time{
			"valid":   time.Now().Add(time.Hour),
			"expired": time.Now().Add(-time.Hour),
			"other":   time.Now().Add(time.Hour),
		} {
			require.NoError(t, store.SaveToken(ctx, &stores.CreateTokenDTO{
				Type:       models.TokenTypesVerificationToken,
				Identifier: value + "@example.com",
				Expires:    expires,
				Token:      value,
			}))
		}

		// Tokens that don't exist, are too old or have another purpose are all "not found".
		_, err := store.UseToken(ctx, "unknown", models.TokenTypesVerificationToken)
		assert.ErrorIs(t, err, shared.ErrTokenNotFound)
		_, err = store.UseToken(ctx, "expired", models.TokenTypesVerificationToken)
		assert.ErrorIs(t, err, shared.ErrTokenNotFound)
		_, err = store.UseToken(ctx, "valid", models.TokenTypesPasswordResetToken)
		assert.ErrorIs(t, err, shared.ErrTokenNotFound)

		// The refused attempt with the wrong purpose didn't use up the token.
		got, err := store.UseToken(ctx, "valid", models.TokenTypesVerificationToken)
		require.NoError(t, err)
		assert.Equal(t, "valid@example.com", got.Identifier)

		// Now it is used up, and the other token isn't.
		_, err = store.UseToken(ctx, "valid", models.TokenTypesVerificationToken)
		assert.ErrorIs(t, err, shared.ErrTokenNotFound)
		_, err = store.UseToken(ctx, "other", models.TokenTypesVerificationToken)
		assert.NoError(t, err)
	})
}

func TestDbTokenStore_GetTokenByValueTypeExpires(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
		store := stores.NewPostgresTokenStore(db)
		// opts := conf.ZeroEnvConfig()

		t.Run("GetTokenByValueTypeExpires-success", func(t *testing.T) {
			tok := &stores.CreateTokenDTO{
				Type:       models.TokenTypesAccessToken,
				Identifier: "user@example.com",
				Expires:    time.Now().UTC().Add(1 * time.Hour),
				Token:      "tok_test_123",
				UserID:     nil,
				Otp:        nil,
			}
			err := store.SaveToken(ctx, tok)
			assert.NoError(t, err)
			got, err := store.GetTokenByValueTypeExpires(ctx, tok.Token, tok.Type, time.Now().UTC())
			assert.NoError(t, err)
			assert.NotNil(t, got)
			assert.Equal(t, tok.Token, got.Token)
		})
		t.Run("GetTokenByValueTypeExpires-fail expired", func(t *testing.T) {
			tok := &stores.CreateTokenDTO{
				Type:       models.TokenTypesAccessToken,
				Identifier: "user@example.com",
				Expires:    time.Now().UTC().Add(-1 * time.Hour),
				Token:      "tok_test_1234",
				UserID:     nil,
				Otp:        nil,
			}
			err := store.SaveToken(ctx, tok)
			assert.NoError(t, err)
			got, err := store.GetTokenByValueTypeExpires(ctx, tok.Token, tok.Type, time.Now().UTC())
			assert.EqualError(t, err, "token not found")
			assert.Nil(t, got)
		})
	})
}

// The database holds only the hash of a refresh token and of the token in an email. So what it
// holds can't be used as a token. The other kinds are saved as they are.
func TestDbTokenStore_TokensAreHashed(t *testing.T) {
	t.Parallel()
	test.SkipIfShort(t)
	tests := []struct {
		tokenType models.TokenTypes
		hashed    bool
	}{
		{models.TokenTypesRefreshToken, true},
		{models.TokenTypesVerificationToken, true},
		{models.TokenTypesPasswordResetToken, true},
		{models.TokenTypesStateToken, false},
	}
	for _, tt := range tests {
		t.Run(string(tt.tokenType), func(t *testing.T) {
			t.Parallel()
			testdb.WithTx(t, func(ctx context.Context, db database.Dbx) {
				store := stores.NewPostgresTokenStore(db)
				require.NoError(t, store.SaveToken(ctx, &stores.CreateTokenDTO{
					Type: tt.tokenType, Token: "value", Identifier: "a@example.com", Expires: time.Now().Add(time.Hour),
				}))
				var saved string
				require.NoError(t, db.QueryRow(ctx, "select token from auth.tokens").Scan(&saved))

				if tt.hashed {
					// Saved: the SHA-256 of the token in hexadecimal. It is refused as a token.
					assert.Equal(t, security.SHA256("value"), saved)
					_, err := store.GetTokenByValueTypeExpires(ctx, saved, tt.tokenType, time.Now())
					assert.ErrorIs(t, err, shared.ErrTokenNotFound)
					_, err = store.UseToken(ctx, saved, tt.tokenType)
					assert.ErrorIs(t, err, shared.ErrTokenNotFound)
				} else {
					assert.Equal(t, "value", saved)
				}

				// The token itself can be looked up and used.
				_, err := store.GetTokenByValueTypeExpires(ctx, "value", tt.tokenType, time.Now())
				assert.NoError(t, err)
				_, err = store.UseToken(ctx, "value", tt.tokenType)
				assert.NoError(t, err)
			})
		})
	}
}
