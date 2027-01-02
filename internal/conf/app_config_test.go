package conf_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tkahng/playground/internal/conf"
)

var requiredSettings = []string{
	"STORAGE_CLIENT_ID", "STORAGE_CLIENT_SECRET", "STORAGE_BUCKET_NAME", "STORAGE_ENDPOINT_URL", "STORAGE_REGION",
	"STRIPE_PUBLISHABLE_KEY", "STRIPE_SECRET_KEY", "STRIPE_WEBHOOK_SECRET", "JWT_SECRET", "ENCRYPTION_KEY",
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

// A server that was set up before SMTP_ENABLED and SMTP_PORT had an effect may have neither, or have
// them empty. It must keep sending email, on the port it always used. Only "false" turns email off.
func TestAppConfigGetter_Smtp(t *testing.T) {
	setRequiredSettings(t)

	t.Run("not set", func(t *testing.T) {
		unsetenv(t, "SMTP_ENABLED")
		unsetenv(t, "SMTP_PORT")
		config := conf.AppConfigGetter()
		assert.True(t, config.SmtpEnabled)
		assert.Equal(t, 587, config.SmtpConfig.Port)
	})

	t.Run("empty", func(t *testing.T) {
		t.Setenv("SMTP_ENABLED", "")
		t.Setenv("SMTP_PORT", "")
		config := conf.AppConfigGetter()
		assert.True(t, config.SmtpEnabled)
		assert.Equal(t, 587, config.SmtpConfig.Port)
	})

	t.Run("set", func(t *testing.T) {
		t.Setenv("SMTP_ENABLED", "false")
		t.Setenv("SMTP_PORT", "2525")
		config := conf.AppConfigGetter()
		assert.False(t, config.SmtpEnabled)
		assert.Equal(t, 2525, config.SmtpConfig.Port)
	})
}

func TestEnvConfig_FeaturesOff(t *testing.T) {
	t.Parallel()
	github := conf.GithubConfig{GithubClientId: "id", GithubClientSecret: "secret"}
	google := conf.GoogleConfig{GoogleClientId: "id", GoogleClientSecret: "secret"}
	ai := conf.AiConfig{GoogleGeminiApiKey: "key"}
	//nolint:exhaustruct
	smtp := conf.SmtpConfig{SmtpEnabled: true}
	tests := []struct {
		name   string
		github conf.GithubConfig
		google conf.GoogleConfig
		ai     conf.AiConfig
		smtp   conf.SmtpConfig
		want   []string
	}{
		{name: "nothing set", want: []string{"AI", "GitHub sign-in", "Google sign-in", "email"}},
		{name: "everything set", github: github, google: google, ai: ai, smtp: smtp},
		{name: "only IDs", github: conf.GithubConfig{GithubClientId: "id"}, google: conf.GoogleConfig{GoogleClientId: "id"}, ai: ai, smtp: smtp,
			want: []string{"GitHub sign-in", "Google sign-in"}},
		{name: "only secrets", github: conf.GithubConfig{GithubClientSecret: "secret"}, google: conf.GoogleConfig{GoogleClientSecret: "secret"}, ai: ai, smtp: smtp,
			want: []string{"GitHub sign-in", "Google sign-in"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			//nolint:exhaustruct
			config := conf.EnvConfig{OAuth2Config: conf.OAuth2Config{GithubConfig: tt.github, GoogleConfig: tt.google}, AiConfig: tt.ai, SmtpConfig: tt.smtp}
			assert.Equal(t, tt.want, config.FeaturesOff())
		})
	}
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

// The app needs its own encryption key. Without a valid one it must stop at the start, and not
// at the first Google or GitHub sign-in.
func TestAppConfigGetter_EncryptionKey(t *testing.T) {
	setRequiredSettings(t)

	t.Run("comes from the environment", func(t *testing.T) {
		key := strings.Repeat("k", 32)
		t.Setenv("ENCRYPTION_KEY", key)
		assert.Equal(t, key, conf.AppConfigGetter().EncryptionKey)
	})

	t.Run("must be set", func(t *testing.T) {
		t.Setenv("ENCRYPTION_KEY", "")
		assert.Panics(t, func() { conf.AppConfigGetter() })
	})

	for _, length := range []int{31, 33} {
		t.Run(fmt.Sprintf("can't have %d characters", length), func(t *testing.T) {
			t.Setenv("ENCRYPTION_KEY", strings.Repeat("k", length))
			assert.PanicsWithValue(t, "ENCRYPTION_KEY must be exactly 32 characters", func() { conf.AppConfigGetter() })
		})
	}
}

func TestAppConfigGetter_TokenLifetimes(t *testing.T) {
	setRequiredSettings(t)
	unsetenv(t, "ACCESS_TOKEN_EXPIRY")
	unsetenv(t, "REFRESH_TOKEN_EXPIRY")

	t.Run("defaults", func(t *testing.T) {
		opts := conf.AppConfigGetter().AuthOptions
		assert.Equal(t, int64(900), opts.AccessToken.Duration)
		assert.Equal(t, int64(604800), opts.RefreshToken.Duration)
	})

	t.Run("empty means the default", func(t *testing.T) {
		t.Setenv("ACCESS_TOKEN_EXPIRY", "")
		t.Setenv("REFRESH_TOKEN_EXPIRY", "")
		opts := conf.AppConfigGetter().AuthOptions
		assert.Equal(t, int64(900), opts.AccessToken.Duration)
		assert.Equal(t, int64(604800), opts.RefreshToken.Duration)
	})

	t.Run("from the environment", func(t *testing.T) {
		t.Setenv("ACCESS_TOKEN_EXPIRY", "60")
		t.Setenv("REFRESH_TOKEN_EXPIRY", "120")
		opts := conf.AppConfigGetter().AuthOptions
		assert.Equal(t, int64(60), opts.AccessToken.Duration)
		assert.Equal(t, int64(120), opts.RefreshToken.Duration)
	})

	for _, name := range []string{"ACCESS_TOKEN_EXPIRY", "REFRESH_TOKEN_EXPIRY"} {
		for _, value := range []string{"0", "-1"} {
			t.Run(name+" can't be "+value, func(t *testing.T) {
				t.Setenv(name, value)
				assert.PanicsWithValue(t, name+" must be above 0", func() { conf.AppConfigGetter() })
			})
		}
	}
}
