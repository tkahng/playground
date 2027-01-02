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

func TestEnvConfig_FeaturesOff(t *testing.T) {
	t.Parallel()
	github := conf.GithubConfig{GithubClientId: "id", GithubClientSecret: "secret"}
	google := conf.GoogleConfig{GoogleClientId: "id", GoogleClientSecret: "secret"}
	ai := conf.AiConfig{GoogleGeminiApiKey: "key"}
	tests := []struct {
		name   string
		github conf.GithubConfig
		google conf.GoogleConfig
		ai     conf.AiConfig
		want   []string
	}{
		{name: "nothing set", want: []string{"AI", "GitHub sign-in", "Google sign-in"}},
		{name: "everything set", github: github, google: google, ai: ai},
		{name: "only IDs", github: conf.GithubConfig{GithubClientId: "id"}, google: conf.GoogleConfig{GoogleClientId: "id"}, ai: ai,
			want: []string{"GitHub sign-in", "Google sign-in"}},
		{name: "only secrets", github: conf.GithubConfig{GithubClientSecret: "secret"}, google: conf.GoogleConfig{GoogleClientSecret: "secret"}, ai: ai,
			want: []string{"GitHub sign-in", "Google sign-in"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			//nolint:exhaustruct
			config := conf.EnvConfig{OAuth2Config: conf.OAuth2Config{GithubConfig: tt.github, GoogleConfig: tt.google}, AiConfig: tt.ai}
			assert.Equal(t, tt.want, config.FeaturesOff())
		})
	}
}

// Pages on the app's own address can always call the API, so that a server without ALLOWED_ORIGINS
// works. The setting adds other addresses.
func TestAppConfig_Origins(t *testing.T) {
	tests := []struct {
		name    string
		appUrl  string
		allowed string
		want    []string
	}{
		{name: "only the app's address", appUrl: "https://app.example.com", want: []string{"https://app.example.com"}},
		{name: "extra addresses", appUrl: "https://app.example.com", allowed: "http://localhost:5173, http://localhost:8080",
			want: []string{"https://app.example.com", "http://localhost:5173", "http://localhost:8080"}},
		{name: "browsers send no path and small letters", appUrl: "https://App.example.com/", allowed: "http://localhost:5173/path",
			want: []string{"https://app.example.com", "http://localhost:5173"}},
		{name: "values that are not addresses", appUrl: "https://app.example.com", allowed: "*,,null,localhost:5173",
			want: []string{"https://app.example.com"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("APP_URL", tt.appUrl)
			t.Setenv("ALLOWED_ORIGINS", tt.allowed)
			assert.Equal(t, tt.want, conf.GetConfig[conf.AppConfig]().Origins())
		})
	}

	// Production may not have the setting at all. That must not stop the start.
	t.Run("setting is missing", func(t *testing.T) {
		t.Setenv("APP_URL", "https://app.example.com")
		unsetenv(t, "ALLOWED_ORIGINS")
		assert.Equal(t, []string{"https://app.example.com"}, conf.GetConfig[conf.AppConfig]().Origins())
	})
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
