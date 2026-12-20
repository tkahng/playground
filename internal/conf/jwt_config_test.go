package conf_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/tkahng/playground/internal/conf"
)

func TestAppConfigGetter_JwtSecret(t *testing.T) {
	for _, name := range []string{
		"STORAGE_CLIENT_ID", "STORAGE_CLIENT_SECRET", "STORAGE_BUCKET_NAME", "STORAGE_ENDPOINT_URL", "STORAGE_REGION",
		"RESEND_API_KEY", "GITHUB_CLIENT_ID", "GITHUB_CLIENT_SECRET", "GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET",
		"STRIPE_PUBLISHABLE_KEY", "STRIPE_SECRET_KEY", "STRIPE_WEBHOOK_SECRET", "GOOGLE_GEMINI_API_KEY",
	} {
		t.Setenv(name, "test")
	}

	t.Run("signs every token type", func(t *testing.T) {
		secret := strings.Repeat("s", 32)
		t.Setenv("JWT_SECRET", secret)
		opts := conf.AppConfigGetter().AuthOptions
		for _, token := range []conf.TokenOption{
			opts.AccessToken, opts.PasswordResetToken, opts.VerificationToken,
			opts.RefreshToken, opts.StateToken, opts.InviteToken,
		} {
			assert.Equal(t, secret, token.Secret, token.Type)
		}
	})

	t.Run("must be set", func(t *testing.T) {
		t.Setenv("JWT_SECRET", "")
		assert.Panics(t, func() { conf.AppConfigGetter() })
	})

	t.Run("must be long enough", func(t *testing.T) {
		t.Setenv("JWT_SECRET", strings.Repeat("s", 31))
		assert.PanicsWithValue(t, "JWT_SECRET must be at least 32 characters", func() { conf.AppConfigGetter() })
	})
}
