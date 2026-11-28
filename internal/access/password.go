package access

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	MinPasswordLen   = 8
	MaxPasswordBytes = 1024
	pbkdf2Iter       = 600_000
	pbkdf2KeyLen     = 32
	pbkdf2SaltLen    = 16
	passwordScheme   = "pbkdf2-sha256"
)

var (
	ErrCredentials  = errors.New("wrong email or password")
	ErrWeakPassword = errors.New("password must be at least 8 characters")
	ErrLongPassword = errors.New("password is too long")
)

var dummySalt = []byte("t12-dummy-salt16")

func ValidatePassword(password string) error {
	if len(password) > MaxPasswordBytes {
		return ErrLongPassword
	}
	if utf8.RuneCountInString(password) < MinPasswordLen {
		return ErrWeakPassword
	}
	return nil
}

func HashPassword(password string) (string, error) {
	if err := ValidatePassword(password); err != nil {
		return "", err
	}
	salt := make([]byte, pbkdf2SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	dk, err := pbkdf2.Key(sha256.New, password, salt, pbkdf2Iter, pbkdf2KeyLen)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s$%d$%s$%s",
		passwordScheme,
		pbkdf2Iter,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(dk),
	), nil
}

func VerifyPassword(encoded, password string) bool {
	if len(password) > MaxPasswordBytes {
		return false
	}
	scheme, rest, ok := strings.Cut(encoded, "$")
	iterStr, rest, ok2 := strings.Cut(rest, "$")
	saltStr, dkStr, ok3 := strings.Cut(rest, "$")
	if !ok || !ok2 || !ok3 || scheme != passwordScheme {
		_, _ = pbkdf2.Key(sha256.New, password, dummySalt, pbkdf2Iter, pbkdf2KeyLen)
		return false
	}
	iter, err := strconv.Atoi(iterStr)
	if err != nil || iter <= 0 || iter > 5_000_000 {
		_, _ = pbkdf2.Key(sha256.New, password, dummySalt, pbkdf2Iter, pbkdf2KeyLen)
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(saltStr)
	want, err2 := base64.RawStdEncoding.DecodeString(dkStr)
	if err1 != nil || err2 != nil || len(salt) == 0 || len(want) != pbkdf2KeyLen {
		_, _ = pbkdf2.Key(sha256.New, password, dummySalt, pbkdf2Iter, pbkdf2KeyLen)
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iter, pbkdf2KeyLen)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}
