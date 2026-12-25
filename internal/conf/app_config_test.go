package conf_test

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/conf"
)

var requiredSettings = []string{
	"STORAGE_CLIENT_ID", "STORAGE_CLIENT_SECRET", "STORAGE_BUCKET_NAME", "STORAGE_ENDPOINT_URL", "STORAGE_REGION",
	"STRIPE_PUBLISHABLE_KEY", "STRIPE_SECRET_KEY", "STRIPE_WEBHOOK_SECRET", "JWT_SECRET",
}

func setRequiredSettings(t *testing.T) {
	t.Helper()
	for _, name := range requiredSettings {
		t.Setenv(name, strings.Repeat("s", 32))
	}
}

// unsetenv removes a variable until the test ends. t.Setenv restores it.
func unsetenv(t *testing.T, name string) {
	t.Helper()
	t.Setenv(name, "")
	require.NoError(t, os.Unsetenv(name))
}

func TestAppConfigGetter_OptionalSettings(t *testing.T) {
	setRequiredSettings(t)
	for _, name := range []string{
		"GITHUB_CLIENT_ID", "GITHUB_CLIENT_SECRET", "GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET", "GOOGLE_GEMINI_API_KEY",
	} {
		unsetenv(t, name)
	}

	config := conf.AppConfigGetter()
	assert.Empty(t, config.GithubConfig)
	assert.Empty(t, config.GoogleConfig)
	assert.False(t, config.AiEnabled())

	t.Setenv("GOOGLE_GEMINI_API_KEY", "test")
	assert.True(t, conf.AppConfigGetter().AiEnabled())
}

func TestAppConfigGetter_RequiredSettings(t *testing.T) {
	setRequiredSettings(t)
	for _, name := range requiredSettings {
		t.Run(name, func(t *testing.T) {
			unsetenv(t, name)
			defer func() {
				err, ok := recover().(error)
				require.True(t, ok, "must stop with an error")
				assert.ErrorContains(t, err, name)
			}()
			conf.AppConfigGetter()
		})
	}
}

func TestAppConfigGetter_JwtSecret(t *testing.T) {
	setRequiredSettings(t)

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
