package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Stored password hashes: "pbkdf2-sha256$<iterations>$<salt>$<key>" with
// base64 (raw URL) salt and key. The iteration count is stored, so it can be
// raised later without breaking existing hashes.
const (
	passwordScheme     = "pbkdf2-sha256"
	passwordIterations = 600_000
	passwordSaltBytes  = 16
	passwordKeyBytes   = 32
)

// HashPassword derives a stored hash for password.
func HashPassword(password string) (string, error) {
	salt := make([]byte, passwordSaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, passwordIterations, passwordKeyBytes)
	if err != nil {
		return "", fmt.Errorf("计算密码哈希: %w", err)
	}
	enc := base64.RawURLEncoding
	return strings.Join([]string{passwordScheme, strconv.Itoa(passwordIterations), enc.EncodeToString(salt), enc.EncodeToString(key)}, "$"), nil
}

// CheckPassword reports whether password matches the stored hash.
func CheckPassword(password, stored string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 4 || parts[0] != passwordScheme {
		return false
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations < 1 {
		return false
	}
	enc := base64.RawURLEncoding
	salt, err1 := enc.DecodeString(parts[2])
	want, err2 := enc.DecodeString(parts[3])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iterations, len(want))
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}

// ValidateAccount checks a new username and password; the message is shown to
// the user as is.
func ValidateAccount(username, password string) string {
	if username == "" || utf8.RuneCountInString(username) > 64 {
		return msgUsernameLength
	}
	for _, r := range username {
		if r <= ' ' || r == 0x7f {
			return msgUsernameSpace
		}
	}
	if n := utf8.RuneCountInString(password); n < 8 || n > 128 {
		return msgPasswordLength
	}
	return ""
}
