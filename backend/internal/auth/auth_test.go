package auth

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gobanking/backend/internal/domain"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestPasswordHashingAndValidation(t *testing.T) {
	if _, err := HashPassword("short"); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatalf("expected ErrPasswordTooShort, got %v", err)
	}
	if _, err := HashPassword(strings.Repeat("a", 73)); !errors.Is(err, ErrPasswordTooLong) {
		t.Fatalf("expected ErrPasswordTooLong, got %v", err)
	}

	hash, err := HashPassword("CorrectHorseBattery99!")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if err := VerifyPassword("CorrectHorseBattery99!", hash); err != nil {
		t.Fatalf("VerifyPassword should succeed: %v", err)
	}
	if err := VerifyPassword("WrongPassword99!", hash); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("expected ErrInvalidPassword, got %v", err)
	}
}

func TestJWTManager_SignVerifyAndSecurityChecks(t *testing.T) {
	mgr := NewJWTManager("test-secret-key-with-at-least-32-characters!!", "gobanking-api", time.Hour)
	custID := uuid.New()
	user := domain.User{
		ID:         uuid.New(),
		Email:      "alice@example.com",
		FullName:   "Alice Example",
		Role:       domain.RoleCustomer,
		CustomerID: &custID,
	}

	tokenStr, exp, err := mgr.GenerateToken(user)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}
	if exp.Before(time.Now()) {
		t.Fatalf("expected future expiration")
	}

	claims, err := mgr.ValidateToken(tokenStr)
	if err != nil {
		t.Fatalf("ValidateToken failed: %v", err)
	}
	if claims.Subject != user.ID.String() || claims.Role != domain.RoleCustomer {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	if claims.CustomerID == nil || *claims.CustomerID != custID {
		t.Fatalf("expected customer_id %s, got %v", custID, claims.CustomerID)
	}

	// Reject token signed with a different secret.
	otherMgr := NewJWTManager("different-secret-key-at-least-32-characters!", "gobanking-api", time.Hour)
	if _, err := otherMgr.ValidateToken(tokenStr); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expected ErrInvalidToken for wrong secret, got %v", err)
	}

	// Reject expired token.
	expiredMgr := NewJWTManager("test-secret-key-with-at-least-32-characters!!", "gobanking-api", -1*time.Minute)
	expiredToken, _, _ := expiredMgr.GenerateToken(user)
	if _, err := mgr.ValidateToken(expiredToken); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expected ErrInvalidToken for expired token, got %v", err)
	}

	// Reject alg=none attack token.
	noneToken := jwt.NewWithClaims(jwt.SigningMethodNone, Claims{
		Email: user.Email,
		Role:  domain.RoleAdmin,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   user.ID.String(),
			Issuer:    "gobanking-api",
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	})
	unsignedStr, _ := noneToken.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if _, err := mgr.ValidateToken(unsignedStr); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expected ErrInvalidToken for alg=none token, got %v", err)
	}
}
