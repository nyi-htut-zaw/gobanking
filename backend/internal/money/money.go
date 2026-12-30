package money

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// MaxTransactionMinor caps single-transaction minor units ($100,000,000,000.00 for 2-decimal currencies)
// well below math.MaxInt64 (~9.22e18) to prevent overflow and unreasonable inputs.
const MaxTransactionMinor int64 = 10_000_000_000_000

var (
	ErrUnsupportedCurrency = errors.New("unsupported ISO-4217 currency code")
	ErrCurrencyMismatch    = errors.New("monetary operation requires matching currencies")
	ErrNegativeAmount      = errors.New("monetary amount cannot be negative")
	ErrNonPositiveAmount   = errors.New("transaction amount must be greater than zero")
	ErrAmountExceedsLimit  = errors.New("transaction amount exceeds maximum allowed limit")
	ErrIntegerOverflow     = errors.New("monetary calculation resulted in integer overflow")
	ErrInvalidDecimal      = errors.New("invalid decimal monetary string")
	ErrPrecisionExceeded   = errors.New("decimal precision exceeds currency minor-unit scale")
)

// currencyExponents defines minor-unit decimal places per ISO-4217 currency code.
// All arithmetic operates exclusively on integer minor units; floating-point types are never used.
var currencyExponents = map[string]int{
	"USD": 2,
	"EUR": 2,
	"GBP": 2,
	"CAD": 2,
	"AUD": 2,
	"SGD": 2,
	"CHF": 2,
	"JPY": 0,
	"BHD": 3,
	"KWD": 3,
}

// CurrencyExponent validates an ISO-4217 code and returns its minor-unit decimal exponent.
func CurrencyExponent(currency string) (int, error) {
	norm := NormalizeCurrency(currency)
	exp, ok := currencyExponents[norm]
	if !ok {
		return 0, fmt.Errorf("%w: %q", ErrUnsupportedCurrency, currency)
	}
	return exp, nil
}

// NormalizeCurrency trims whitespace and uppercases a currency code.
func NormalizeCurrency(currency string) string {
	return strings.ToUpper(strings.TrimSpace(currency))
}

// ValidateTransactionMinor ensures a minor-unit transaction amount is strictly positive and within bounds.
func ValidateTransactionMinor(minor int64, currency string) error {
	if _, err := CurrencyExponent(currency); err != nil {
		return err
	}
	if minor <= 0 {
		return ErrNonPositiveAmount
	}
	if minor > MaxTransactionMinor {
		return ErrAmountExceedsLimit
	}
	return nil
}

// CheckedAdd performs overflow-safe 64-bit integer addition.
func CheckedAdd(a, b int64) (int64, error) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, ErrIntegerOverflow
	}
	return a + b, nil
}

// CheckedSub performs overflow-safe 64-bit integer subtraction.
func CheckedSub(a, b int64) (int64, error) {
	if (b < 0 && a > math.MaxInt64+b) || (b > 0 && a < math.MinInt64+b) {
		return 0, ErrIntegerOverflow
	}
	return a - b, nil
}

// Amount is an immutable value object pairing an exact int64 minor-unit amount with an ISO-4217 currency.
type Amount struct {
	Minor    int64  `json:"amount_minor"`
	Currency string `json:"currency"`
}

// NewAmount constructs a validated Amount from integer minor units.
func NewAmount(minor int64, currency string) (Amount, error) {
	norm := NormalizeCurrency(currency)
	if _, err := CurrencyExponent(norm); err != nil {
		return Amount{}, err
	}
	return Amount{Minor: minor, Currency: norm}, nil
}

// NewNonNegativeAmount constructs a validated non-negative Amount (used for account balances).
func NewNonNegativeAmount(minor int64, currency string) (Amount, error) {
	if minor < 0 {
		return Amount{}, ErrNegativeAmount
	}
	return NewAmount(minor, currency)
}

// NewPositiveTransactionAmount constructs a validated positive transaction Amount.
func NewPositiveTransactionAmount(minor int64, currency string) (Amount, error) {
	if err := ValidateTransactionMinor(minor, currency); err != nil {
		return Amount{}, err
	}
	return Amount{Minor: minor, Currency: NormalizeCurrency(currency)}, nil
}

// Add returns a + other after verifying matching currency and absence of int64 overflow.
func (a Amount) Add(other Amount) (Amount, error) {
	if a.Currency != other.Currency {
		return Amount{}, fmt.Errorf("%w: %s vs %s", ErrCurrencyMismatch, a.Currency, other.Currency)
	}
	sum, err := CheckedAdd(a.Minor, other.Minor)
	if err != nil {
		return Amount{}, err
	}
	return Amount{Minor: sum, Currency: a.Currency}, nil
}

// Sub returns a - other after verifying matching currency and absence of int64 overflow.
func (a Amount) Sub(other Amount) (Amount, error) {
	if a.Currency != other.Currency {
		return Amount{}, fmt.Errorf("%w: %s vs %s", ErrCurrencyMismatch, a.Currency, other.Currency)
	}
	diff, err := CheckedSub(a.Minor, other.Minor)
	if err != nil {
		return Amount{}, err
	}
	return Amount{Minor: diff, Currency: a.Currency}, nil
}

// FormatDecimal renders the Amount as a deterministic fixed-point decimal string (e.g., "125.50").
func (a Amount) FormatDecimal() string {
	return FormatMinor(a.Minor, a.Currency)
}

// FormatMinor formats integer minor units into an exact fixed-point string without floating-point operations.
func FormatMinor(minor int64, currency string) string {
	exp, err := CurrencyExponent(currency)
	if err != nil {
		exp = 2
	}

	negative := minor < 0
	var abs uint64
	if minor == math.MinInt64 {
		abs = uint64(math.MaxInt64) + 1
	} else if negative {
		abs = uint64(-minor)
	} else {
		abs = uint64(minor)
	}

	sign := ""
	if negative {
		sign = "-"
	}

	if exp == 0 {
		return fmt.Sprintf("%s%d", sign, abs)
	}

	scale := pow10Uint(exp)
	whole := abs / scale
	frac := abs % scale
	return fmt.Sprintf("%s%d.%0*d", sign, whole, exp, frac)
}

// ParseDecimal parses an exact decimal string (e.g., "1250.75") into an Amount using pure integer parsing.
// It rejects scientific notation, excess fractional digits (preventing silent rounding), and overflow.
func ParseDecimal(raw string, currency string) (Amount, error) {
	normCurrency := NormalizeCurrency(currency)
	exp, err := CurrencyExponent(normCurrency)
	if err != nil {
		return Amount{}, err
	}

	s := strings.TrimSpace(raw)
	if s == "" {
		return Amount{}, ErrInvalidDecimal
	}

	negative := false
	switch s[0] {
	case '-':
		negative = true
		s = s[1:]
	case '+':
		s = s[1:]
	}

	if s == "" {
		return Amount{}, ErrInvalidDecimal
	}

	parts := strings.Split(s, ".")
	if len(parts) > 2 {
		return Amount{}, ErrInvalidDecimal
	}

	wholeStr := parts[0]
	fracStr := ""
	if len(parts) == 2 {
		fracStr = parts[1]
		if wholeStr == "" && fracStr == "" {
			return Amount{}, ErrInvalidDecimal
		}
		// Reject trailing dot like "10." to enforce explicit formatting.
		if fracStr == "" {
			return Amount{}, ErrInvalidDecimal
		}
	}
	if wholeStr == "" {
		wholeStr = "0"
	}

	if len(fracStr) > exp {
		return Amount{}, fmt.Errorf("%w: %s supports at most %d decimal places", ErrPrecisionExceeded, normCurrency, exp)
	}

	wholeVal, err := parseAsciiDigits(wholeStr)
	if err != nil {
		return Amount{}, err
	}

	// Pad fractional digits on the right up to exp places (e.g., "12.5" -> "50" for USD).
	if exp > len(fracStr) {
		fracStr += strings.Repeat("0", exp-len(fracStr))
	}

	var fracVal uint64
	if fracStr != "" {
		fracVal, err = parseAsciiDigits(fracStr)
		if err != nil {
			return Amount{}, err
		}
	}

	scale := pow10Uint(exp)
	if wholeVal > uint64(math.MaxInt64)/scale {
		return Amount{}, ErrIntegerOverflow
	}
	totalUnsigned := wholeVal * scale
	if totalUnsigned > uint64(math.MaxInt64)-fracVal {
		return Amount{}, ErrIntegerOverflow
	}
	totalUnsigned += fracVal

	minor := int64(totalUnsigned)
	if negative && minor != 0 {
		minor = -minor
	}

	return Amount{
		Minor:    minor,
		Currency: normCurrency,
	}, nil
}

func parseAsciiDigits(s string) (uint64, error) {
	if s == "" {
		return 0, ErrInvalidDecimal
	}
	var val uint64
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch < '0' || ch > '9' {
			return 0, ErrInvalidDecimal
		}
		digit := uint64(ch - '0')
		if val > (math.MaxUint64-digit)/10 {
			return 0, ErrIntegerOverflow
		}
		val = val*10 + digit
	}
	return val, nil
}

func pow10Uint(exp int) uint64 {
	res := uint64(1)
	for i := 0; i < exp; i++ {
		res *= 10
	}
	return res
}
