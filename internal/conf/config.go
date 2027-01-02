package conf

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/caarlos0/env/v11"
	_ "github.com/joho/godotenv/autoload"
)

type JobsConfig struct {
	PollerInterval int64 `env:"POLLER_INTERVAL" envDefault:"1"` // Default
	JobTimeout     int64 `env:"JOB_TIMEOUT" envDefault:"30"`
}

// Duration: 3600, // 1hr
type StorageConfig struct {
	ClientId      string `env:"STORAGE_CLIENT_ID" required:"true" json:"client_id"`
	ClientSecret  string `env:"STORAGE_CLIENT_SECRET" required:"true" json:"client_secret"`
	BucketName    string `env:"STORAGE_BUCKET_NAME" required:"true" json:"bucket_name"`
	EndpointUrl   string `env:"STORAGE_ENDPOINT_URL" required:"true" json:"endpoint_url"`
	Region        string `env:"STORAGE_REGION" required:"true" json:"region"`
	PublicBaseURL string `env:"STORAGE_PUBLIC_BASE_URL" envDefault:"" json:"public_base_url"`
}
type AppConfig struct {
	AppUrl        string `env:"APP_URL" envDefault:"http://localhost:8080"`
	AppName       string `env:"APP_NAME" envDefault:"Playground"`
	SenderName    string `env:"SENDER_NAME" envDefault:"info"`
	SenderAddress string `env:"SENDER_ADDRESS" envDefault:"Hb4k@notifications.k2dv.io"`
	AppEnv        string `env:"APP_ENV" envDefault:"development"` // can be development, staging, production
	Debug         bool   `env:"DEBUG" envDefault:"false"`
	OtelEnabled   bool   `env:"OTEL_ENABLED" envDefault:"false"`
	// AllowedOrigins are other addresses whose pages may call the API. AppUrl is always allowed.
	AllowedOrigins []string `env:"ALLOWED_ORIGINS" envDefault:""`
}

// Origins lists the addresses whose pages may call the API, in the form that browsers send: only
// the scheme, host and port. Values without a scheme and host are left out.
func (c AppConfig) Origins() []string {
	var origins []string
	for _, address := range append([]string{c.AppUrl}, c.AllowedOrigins...) {
		u, err := url.Parse(strings.TrimSpace(address))
		if err != nil || u.Scheme == "" || u.Host == "" {
			continue
		}
		origins = append(origins, strings.ToLower(u.Scheme+"://"+u.Host))
	}
	return origins
}

type DBConfig struct {
	User     string `env:"DATABASE_USER,expand" envDefault:"postgres"`
	Password string `env:"DATABASE_PASSWORD,expand" envDefault:"postgres"`
	Host     string `env:"DATABASE_HOST,expand" envDefault:"localhost"`
	Port     string `env:"DATABASE_PORT,expand" envDefault:"5432"`
	Db       string `env:"DATABASE_DB,expand" envDefault:"playground"`
	SSL      string `env:"DATABASE_SSL,expand" envDefault:"disable"` // sslmode: disable, prefer, require, verify-ca, verify-full, allow
	// DatabaseUrl string `env:"DATABASE_URL,expand" envDefault:"postgres://${DATABASE_USER}:${DATABASE_PASSWORD}@${DATABASE_HOST}:${DATABASE_PORT}/${DATABASE_DB}?sslmode=${DATABASE_SSL}"`
}

func (c *DBConfig) GetDatabaseURL() string {
	url := fmt.Sprintf(
		"postgres://%s:%s@%s:%s/%s?sslmode=%s",
		c.User, c.Password, c.Host, c.Port, c.Db, c.SSL,
	)
	return url
}

type SmtpConfig struct {
	Host      string `env:"SMTP_HOST" envDefault:""`
	Port      string `env:"SMTP_PORT" envDefault:""`
	Username  string `env:"SMTP_USERNAME" envDefault:""`
	EmailPass string `env:"SMTP_PASSWORD" envDefault:""`
	TLS       bool   `env:"SMTP_TLS" envDefault:"false"`
	Enabled   bool   `env:"SMTP_ENABLED" envDefault:"false"`
}
type GithubConfig struct {
	GithubClientId     string `env:"GITHUB_CLIENT_ID" envDefault:""`
	GithubClientSecret string `env:"GITHUB_CLIENT_SECRET" envDefault:""`
}

func (c GithubConfig) GithubEnabled() bool {
	return c.GithubClientId != "" && c.GithubClientSecret != ""
}

type GoogleConfig struct {
	GoogleClientId     string `env:"GOOGLE_CLIENT_ID" envDefault:""`
	GoogleClientSecret string `env:"GOOGLE_CLIENT_SECRET" envDefault:""`
}

func (c GoogleConfig) GoogleEnabled() bool {
	return c.GoogleClientId != "" && c.GoogleClientSecret != ""
}

type OAuth2Config struct {
	GithubConfig
	GoogleConfig
	AuthCallback string `env:"AUTH_CALLBACK" envDefault:"/api/auth/callback"`
}

type StripeConfig struct {
	PublicKey    string `env:"STRIPE_PUBLISHABLE_KEY"`
	ApiKey       string `env:"STRIPE_SECRET_KEY"`
	Webhook      string `env:"STRIPE_WEBHOOK_SECRET"`
	StripeAppUrl string `env:"APP_URL" envDefault:"http://localhost:5173"`
}

type AiConfig struct {
	GoogleGeminiApiKey string `env:"GOOGLE_GEMINI_API_KEY" envDefault:""`
}

// AiEnabled says whether AI is set up. Without a key the app runs, but can't use AI.
func (c AiConfig) AiEnabled() bool {
	return c.GoogleGeminiApiKey != ""
}

type Options struct {
	Debug bool   `doc:"Enable debug logging" default:"true" short:"d"`
	Host  string `doc:"Hostname to listen on." default:"localhost"`
	Port  int    `doc:"Port to listen on." short:"p" default:"8080"`
}

// minJwtSecretLength is the shortest key RFC 7518 allows for HS256.
const minJwtSecretLength = 32

// testJwtSecret signs tokens in tests, which run without JWT_SECRET.
const testJwtSecret = "test-secret-test-secret-test-secret"

// encryptionKeyLength is the key size that AES-256 needs.
const encryptionKeyLength = 32

// testEncryptionKey is used in tests, which run without ENCRYPTION_KEY.
const testEncryptionKey = "test-encryption-key-32-chars-abc"

// EncryptionConfig is not part of AppConfig, because the logger and the tests load that one
// without ENCRYPTION_KEY.
type EncryptionConfig struct {
	EncryptionKey string `env:"ENCRYPTION_KEY,required,notEmpty" json:"-"`
}

type JwtConfig struct {
	JwtSecret string `env:"JWT_SECRET,required,notEmpty" json:"-"`
	// Token lifetimes, in seconds.
	AccessTokenExpiry  int64 `env:"ACCESS_TOKEN_EXPIRY" envDefault:"900"`     // 15min
	RefreshTokenExpiry int64 `env:"REFRESH_TOKEN_EXPIRY" envDefault:"604800"` // 7days
}

// authOptionsFromEnv panics when JWT_SECRET is missing or too short, so the app
// doesn't start without a private signing key. It also panics when a token lifetime
// isn't above 0, because those tokens would expire at once.
func authOptionsFromEnv() AuthOptions {
	cfg := GetConfig[JwtConfig]()
	if len(cfg.JwtSecret) < minJwtSecretLength {
		panic(fmt.Sprintf("JWT_SECRET must be at least %d characters", minJwtSecretLength))
	}
	if cfg.AccessTokenExpiry <= 0 {
		panic("ACCESS_TOKEN_EXPIRY must be above 0")
	}
	if cfg.RefreshTokenExpiry <= 0 {
		panic("REFRESH_TOKEN_EXPIRY must be above 0")
	}
	opts := NewTokenOptions(cfg.JwtSecret)
	opts.AccessToken.Duration = cfg.AccessTokenExpiry
	opts.RefreshToken.Duration = cfg.RefreshTokenExpiry
	return opts
}

// ZeroEnvConfig returns the config for tests.
func ZeroEnvConfig() *EnvConfig {
	appEnv := GetConfig[AppConfig]()
	dbEnv := GetConfig[DBConfig]()
	if dbEnv.Db == "playground" {
		dbEnv.Db = "playground_test"
	}
	//nolint:exhaustruct
	return &EnvConfig{
		Db:               dbEnv,
		AppConfig:        appEnv,
		AuthOptions:      NewTokenOptions(testJwtSecret),
		EncryptionConfig: EncryptionConfig{EncryptionKey: testEncryptionKey},
	}
}

type EnvConfig struct {
	Options
	Db DBConfig
	JobsConfig
	AppConfig
	OAuth2Config
	StripeConfig
	StorageConfig
	AiConfig
	SmtpConfig
	AuthOptions
	EncryptionConfig
}

// FeaturesOff names the optional features whose settings are missing or incomplete.
func (c *EnvConfig) FeaturesOff() []string {
	var off []string
	if !c.AiEnabled() {
		off = append(off, "AI")
	}
	if !c.GithubEnabled() {
		off = append(off, "GitHub sign-in")
	}
	if !c.GoogleEnabled() {
		off = append(off, "Google sign-in")
	}
	return off
}

func AppConfigGetter() *EnvConfig {
	var config EnvConfig
	if err := env.ParseWithOptions(&config, env.Options{
		RequiredIfNoDef: true,
	}); err != nil {
		panic(err)
	}
	if len(config.EncryptionKey) != encryptionKeyLength {
		panic(fmt.Sprintf("ENCRYPTION_KEY must be exactly %d characters", encryptionKeyLength))
	}
	config.AuthOptions = authOptionsFromEnv()
	return &config
}

func GetConfig[T any]() T {
	var config T
	if err := env.ParseWithOptions(&config, env.Options{
		RequiredIfNoDef: true,
	}); err != nil {
		panic(err)
	}
	return config
}
