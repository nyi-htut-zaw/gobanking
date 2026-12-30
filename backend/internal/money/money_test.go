package money

import (
	"errors"
	"math"
	"testing"
)

func TestParseDecimalAndFormatMinor_ExactNoFloatingPointDrift(t *testing.T) {
	// Classic IEEE-754 float trap: 0.1 + 0.2 = 0.30000000000000004, 19.99 * 100 = 1998.9999999999998
	a, err := ParseDecimal("0.10", "USD")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	b, err := ParseDecimal("0.20", "USD")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	sum, err := a.Add(b)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sum.Minor != 30 || sum.FormatDecimal() != "0.30" {
		t.Fatalf("expected 30 minor units ('0.30'), got %d (%q)", sum.Minor, sum.FormatDecimal())
	}

	price, err := ParseDecimal("19.99", "usd")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if price.Minor != 1999 || price.Currency != "USD" || price.FormatDecimal() != "19.99" {
		t.Fatalf("unexpected parsed amount: %+v (%s)", price, price.FormatDecimal())
	}
}

func TestParseDecimal_MultiCurrencyScales(t *testing.T) {
	cases := []struct {
		raw           string
		currency      string
		expectedMinor int64
		expectedStr   string
	}{
		{"1250", "USD", 125000, "1250.00"},
		{"1250.5", "USD", 125050, "1250.50"},
		{"0.05", "EUR", 5, "0.05"},
		{".75", "GBP", 75, "0.75"},
		{"-42.10", "USD", -4210, "-42.10"},
		{"15000", "JPY", 15000, "15000"},
		{"12.345", "KWD", 12345, "12.345"},
	}

	for _, tc := range cases {
		amt, err := ParseDecimal(tc.raw, tc.currency)
		if err != nil {
			t.Fatalf("ParseDecimal(%q, %q) failed: %v", tc.raw, tc.currency, err)
		}
		if amt.Minor != tc.expectedMinor {
			t.Errorf("ParseDecimal(%q, %q) minor = %d, want %d", tc.raw, tc.currency, amt.Minor, tc.expectedMinor)
		}
		if got := amt.FormatDecimal(); got != tc.expectedStr {
			t.Errorf("FormatDecimal(%d, %q) = %q, want %q", amt.Minor, amt.Currency, got, tc.expectedStr)
		}
	}
}

func TestParseDecimal_RejectsInvalidAndExcessPrecision(t *testing.T) {
	invalidCases := []struct {
		raw         string
		currency    string
		expectedErr error
	}{
		{"10.555", "USD", ErrPrecisionExceeded}, // Must reject rather than silently round
		{"100.5", "JPY", ErrPrecisionExceeded},
		{"1e5", "USD", ErrInvalidDecimal},
		{"abc", "USD", ErrInvalidDecimal},
		{"10.", "USD", ErrInvalidDecimal},
		{"", "USD", ErrInvalidDecimal},
		{"10.00", "XYZ", ErrUnsupportedCurrency},
	}

	for _, tc := range invalidCases {
		_, err := ParseDecimal(tc.raw, tc.currency)
		if !errors.Is(err, tc.expectedErr) {
			t.Errorf("ParseDecimal(%q, %q) err = %v, want %v", tc.raw, tc.currency, err, tc.expectedErr)
		}
	}
}

func TestAmountArithmetic_OverflowAndValidation(t *testing.T) {
	if _, err := CheckedAdd(math.MaxInt64, 1); !errors.Is(err, ErrIntegerOverflow) {
		t.Errorf("expected overflow on MaxInt64 + 1, got %v", err)
	}
	if _, err := CheckedSub(math.MinInt64, 1); !errors.Is(err, ErrIntegerOverflow) {
		t.Errorf("expected overflow on MinInt64 - 1, got %v", err)
	}

	usd, _ := NewAmount(5000, "USD")
	eur, _ := NewAmount(2000, "EUR")
	if _, err := usd.Add(eur); !errors.Is(err, ErrCurrencyMismatch) {
		t.Errorf("expected currency mismatch error, got %v", err)
	}

	if _, err := NewNonNegativeAmount(-1, "USD"); !errors.Is(err, ErrNegativeAmount) {
		t.Errorf("expected negative amount rejection, got %v", err)
	}
	if _, err := NewPositiveTransactionAmount(0, "USD"); !errors.Is(err, ErrNonPositiveAmount) {
		t.Errorf("expected non-positive transaction amount rejection, got %v", err)
	}
	if _, err := NewPositiveTransactionAmount(MaxTransactionMinor+1, "USD"); !errors.Is(err, ErrAmountExceedsLimit) {
		t.Errorf("expected max limit error, got %v", err)
	}
}
