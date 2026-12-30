package domain

import (
	"errors"
	"testing"
)

func TestAppError_UnwrapAndMatching(t *testing.T) {
	appErr := NewError(CodeInsufficientFunds, "available balance is 50.00 USD", ErrInsufficientFunds)

	if !errors.Is(appErr, ErrInsufficientFunds) {
		t.Fatalf("expected errors.Is to match ErrInsufficientFunds")
	}

	var extracted *AppError
	if !errors.As(appErr, &extracted) {
		t.Fatalf("expected errors.As to extract *AppError")
	}
	if extracted.Code != CodeInsufficientFunds {
		t.Errorf("expected code %s, got %s", CodeInsufficientFunds, extracted.Code)
	}

	valErr := NewValidationError("invalid request body", map[string]any{"amount_minor": "must be > 0"})
	if !errors.Is(valErr, ErrValidation) {
		t.Fatalf("expected validation error to wrap ErrValidation")
	}
	if valErr.Details["amount_minor"] != "must be > 0" {
		t.Errorf("unexpected validation details: %+v", valErr.Details)
	}
}
