// Package domain contains business values and validation, without storage or transport.
package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrValidation     = errors.New("validation failed")
	ErrBudgetExceeded = errors.New("budget exceeded")
	ErrNotFound       = errors.New("not found")
	ErrConflict       = errors.New("email already registered")
	ErrUnauthorized   = errors.New("invalid credentials")
)

func Invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrValidation, fmt.Sprintf(format, args...))
}

// Money is an integer number of kopecks; JSON exposes exact decimal rubles.
// This avoids floating point errors both in storage and during concurrent imports.
type Money int64

const MaxMoney Money = 100_000_000_000_00 // 100 billion rubles per input/total.
var decimal = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]{1,2})?$`)

func ParseMoney(raw string) (Money, error) {
	raw = strings.TrimSpace(raw)
	if !decimal.MatchString(raw) {
		return 0, Invalid("amount must be a non-negative decimal with at most 2 fractional digits")
	}
	parts := strings.SplitN(raw, ".", 2)
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || whole > int64(MaxMoney)/100 {
		return 0, Invalid("amount too large")
	}
	var fraction int64
	if len(parts) == 2 {
		s := parts[1]
		if len(s) == 1 {
			s += "0"
		}
		fraction, _ = strconv.ParseInt(s, 10, 64)
	}
	result := Money(whole*100 + fraction)
	if result > MaxMoney {
		return 0, Invalid("amount too large")
	}
	return result, nil
}
func (m Money) String() string               { return fmt.Sprintf("%d.%02d", m/100, m%100) }
func (m Money) MarshalJSON() ([]byte, error) { return []byte(m.String()), nil }
func (m *Money) UnmarshalJSON(b []byte) error {
	if bytes.Equal(b, []byte("null")) {
		return Invalid("amount cannot be null")
	}
	var v any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		return Invalid("invalid amount")
	}
	n, ok := v.(json.Number)
	if !ok {
		return Invalid("amount must be a JSON number")
	}
	parsed, err := ParseMoney(n.String())
	if err == nil {
		*m = parsed
	}
	return err
}

type Budget struct {
	Category string `json:"category"`
	Limit    Money  `json:"limit"`
}
type Transaction struct {
	ID          int64  `json:"id"`
	Amount      Money  `json:"amount"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Date        string `json:"date"`
}
type CategorySummary struct {
	Category    string   `json:"category"`
	Amount      Money    `json:"amount"`
	Limit       *Money   `json:"limit"`
	UsedPercent *float64 `json:"used_percent"`
}
type Report struct {
	From       string            `json:"from"`
	To         string            `json:"to"`
	Total      Money             `json:"total"`
	Categories []CategorySummary `json:"categories"`
}
type RowError struct {
	Index int    `json:"index"`
	Error string `json:"error"`
}
type ImportResult struct {
	Accepted    int        `json:"accepted"`
	Rejected    int        `json:"rejected"`
	Unprocessed int        `json:"unprocessed"`
	Errors      []RowError `json:"errors"`
}

func Category(s string) error {
	if s != strings.TrimSpace(s) || utf8.RuneCountInString(s) < 1 || utf8.RuneCountInString(s) > 100 {
		return Invalid("category must contain 1..100 characters without edge spaces")
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return Invalid("category contains control characters")
		}
	}
	return nil
}
func (b Budget) Validate() error {
	if err := Category(b.Category); err != nil {
		return err
	}
	if b.Limit <= 0 || b.Limit > MaxMoney {
		return Invalid("limit must be positive and within allowed range")
	}
	return nil
}
func (t Transaction) Validate() error {
	if err := Category(t.Category); err != nil {
		return err
	}
	if t.Amount <= 0 || t.Amount > MaxMoney {
		return Invalid("amount must be positive and within allowed range")
	}
	if strings.ContainsRune(t.Description, 0) {
		return Invalid("description contains a null character")
	}
	if utf8.RuneCountInString(t.Description) > 500 {
		return Invalid("description exceeds 500 characters")
	}
	if _, err := Date(t.Date); err != nil {
		return err
	}
	return nil
}
func Date(s string) (time.Time, error) {
	t, e := time.Parse("2006-01-02", s)
	if e != nil || t.Year() < 1 || t.Format("2006-01-02") != s {
		return t, Invalid("date must be YYYY-MM-DD")
	}
	return t, nil
}
func Period(from, to string) error {
	f, e := Date(from)
	if e != nil {
		return e
	}
	t, e := Date(to)
	if e != nil {
		return e
	}
	if f.After(t) {
		return Invalid("from must not be after to")
	}
	return nil
}
func Allowed(spent, amount, limit Money) bool { return spent <= limit && amount <= limit-spent }
