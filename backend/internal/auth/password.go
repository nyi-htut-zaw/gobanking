package auth

import (
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

const (
	MinPasswordLength = 8
	MaxPasswordBytes  = 72 // bcrypt truncates inputs longer than 72 bytes
)

var (
	ErrPasswordTooShort = fmt.Errorf("password must be at least %d characters", MinPasswordLength)
	ErrPasswordTooLong  = fmt.Errorf("password must not exceed %d bytes", MaxPasswordBytes)
	ErrInvalidPassword  = errors.New("invalid password")
)

// dummyHash is used during login when an email does not exist to equalize bcrypt timing.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("timing-equalizer-placeholder-key"), bcrypt.DefaultCost)

// HashPassword validates password length boundaries and generates a bcrypt digest.
func HashPassword(plain string) (string, error) {
	if len([]rune(plain)) < MinPasswordLength {
		return "", ErrPasswordTooShort
	}
	if len([]byte(plain)) > MaxPasswordBytes {
		return "", ErrPasswordTooLong
	}
	hashed, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("bcrypt hash: %w", err)
	}
	return string(hashed), nil
}

// VerifyPassword compares a candidate plaintext password against a stored bcrypt hash.
func VerifyPassword(plain, hash string) error {
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)); err != nil {
		return ErrInvalidPassword
	}
	return nil
}

// ConsumeDummyVerify performs a constant-cost bcrypt comparison to mitigate user-enumeration timing attacks.
func ConsumeDummyVerify(plain string) {
	_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(plain))
}
