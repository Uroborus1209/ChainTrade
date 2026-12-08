package accounts

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const memoryKiB = 32 * 1024
const iterations = 3
const parallelism = 1
const prefix = "$argon2id$v=19$m=32768,t=3,p=1$"

var ErrPassword = errors.New("password policy or verification failed")
var raw64 = base64.RawStdEncoding.Strict()

func validPassword(p []byte) bool {
	return len(p) <= 256 && utf8.Valid(p) && utf8.RuneCount(p) >= PasswordMinChars && !bytes.ContainsAny(p, "\x00\r\n")
}

// ValidatePassword：校验当前构建模式下的密码规则。
func ValidatePassword(p []byte) error {
	if !validPassword(p) {
		return ErrPassword
	}
	return nil
}
func derive(p, s []byte) []byte { return argon2.IDKey(p, s, iterations, memoryKiB, parallelism, 32) }
func Hash(p []byte) (string, error) {
	if !validPassword(p) {
		return "", ErrPassword
	}
	salt := make([]byte, 16)
	if _, e := rand.Read(salt); e != nil {
		return "", e
	}
	key := derive(p, salt)
	defer clear(key)
	return prefix + raw64.EncodeToString(salt) + "$" + raw64.EncodeToString(key), nil
}
func parseHash(h string) ([]byte, []byte, bool) {
	if len(h) > 128 || !strings.HasPrefix(h, prefix) {
		return nil, nil, false
	}
	parts := strings.Split(strings.TrimPrefix(h, prefix), "$")
	if len(parts) != 2 {
		return nil, nil, false
	}
	salt, e := raw64.DecodeString(parts[0])
	key, f := raw64.DecodeString(parts[1])
	if e != nil || f != nil || len(salt) != 16 || len(key) != 32 {
		return nil, nil, false
	}
	return salt, key, true
}
func Verify(p []byte, h string) bool {
	if !validPassword(p) {
		return false
	}
	s, k, ok := parseHash(h)
	if !ok {
		return false
	}
	defer clear(k)
	got := derive(p, s)
	defer clear(got)
	return subtle.ConstantTimeCompare(got, k) == 1
}
