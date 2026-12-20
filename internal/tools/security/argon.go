package security

import (
	"testing"

	"github.com/alexedwards/argon2id"
)

// HashPassword hashes a password for storage. Hashes contain their own settings, so
// changing them here doesn't affect existing passwords.
func HashPassword(password string) (string, error) {
	return CreateHash(password, passwordParams(testing.Testing()))
}

// passwordParams returns cheap settings inside a test binary, where hashing would
// otherwise take most of the time.
func passwordParams(testBinary bool) *argon2id.Params {
	if testBinary {
		return &argon2id.Params{Memory: 64, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	}
	return argon2id.DefaultParams
}

func CreateHash(password string, params *argon2id.Params) (hash string, err error) {
	return argon2id.CreateHash(password, params)
}

func ComparePasswordAndHash(password string, hash string) (match bool, err error) {
	return argon2id.ComparePasswordAndHash(password, hash)
}
