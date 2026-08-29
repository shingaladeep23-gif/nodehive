// Package money is the currency vocabulary for the control plane (PAY-2,
// founder ruling 2026-08-26: price in INR for Indian customers, USD elsewhere).
//
// Before this, currency was an unstated assumption: every amount column was
// named *_usd and nothing recorded what a number actually meant. An amount
// without a currency is a bug waiting to be a refund, so currency is now
// explicit on every money row and pinned to the account by a database
// constraint (see migration 0019).
//
// This package is pure and DB-free on purpose — currency rules are the kind of
// thing that must be provable without standing up Postgres.
package money

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// Supported currencies. Adding one here is NOT enough to sell in it: a currency
// with no price list is refused at the point of sale (see HasPriceList callers),
// which is what keeps a half-configured currency from quietly charging someone.
const (
	USD = "USD"
	INR = "INR"
)

var (
	ErrUnsupportedCurrency = errors.New("unsupported_currency")
	ErrAmountRange         = errors.New("amount_out_of_range")
)

// Currency describes one billing currency.
type Currency struct {
	Code   string
	Symbol string
	// MinorUnits is the exponent for the smallest unit (2 => cents/paise).
	MinorUnits int
	// TopUpMin/TopUpMax bound a single top-up. These are GUARDRAILS, not
	// prices: they stop a fat-fingered ₹500000 or a $0.01 top-up, and the
	// founder can move them freely without any pricing decision. They are
	// deliberately NOT derived from an exchange rate — nothing in this package
	// converts between currencies, because the whole point of the founder's
	// ruling is that a customer is priced, charged, and credited in ONE
	// currency, end to end, with no conversion anywhere.
	TopUpMin float64
	TopUpMax float64
}

var supported = map[string]Currency{
	USD: {Code: USD, Symbol: "$", MinorUnits: 2, TopUpMin: 5, TopUpMax: 5000},
	INR: {Code: INR, Symbol: "₹", MinorUnits: 2, TopUpMin: 400, TopUpMax: 400000},
}

// Normalize upper-cases and trims a currency code.
func Normalize(code string) string { return strings.ToUpper(strings.TrimSpace(code)) }

// Lookup returns the currency definition, or false if we do not support it.
func Lookup(code string) (Currency, bool) {
	c, ok := supported[Normalize(code)]
	return c, ok
}

// Supported reports whether code is a currency the system knows.
func Supported(code string) bool {
	_, ok := supported[Normalize(code)]
	return ok
}

// All returns the supported currency codes, for admin surfaces.
func All() []string { return []string{USD, INR} }

// ForCountry maps an ISO-3166 alpha-2 billing country to its billing currency.
//
// This is evaluated ONCE, at signup, and the result is stored on the account.
// It is deliberately not re-derived per request from an IP or an Accept-Language
// header: a customer's currency must not change because they travelled, and a
// price that moves under someone mid-session is indefensible. Changing it later
// is an admin action (see the admin billing-currency endpoint), not an inference.
func ForCountry(countryISO2 string) string {
	if Normalize(countryISO2) == "IN" {
		return INR
	}
	return USD
}

// ToMinorUnits converts an amount denominated in `currency` into that
// currency's integer smallest unit, for a payment processor that charges in
// minor units (paise, cents).
//
// Note what is absent: there is no exchange rate parameter. The amount is
// already in the currency being charged, because the customer is priced and
// credited in that same currency. FX conversion was removed with PAY-2 — it
// existed only while a USD price was being charged in another currency, which
// is precisely the drift the founder's ruling eliminates.
func ToMinorUnits(amount float64, currency string) (int64, error) {
	c, ok := Lookup(currency)
	if !ok {
		return 0, fmt.Errorf("%w: %q", ErrUnsupportedCurrency, currency)
	}
	if amount < c.TopUpMin || amount > c.TopUpMax {
		return 0, fmt.Errorf("%w: %.2f %s not in [%.2f, %.2f]",
			ErrAmountRange, amount, c.Code, c.TopUpMin, c.TopUpMax)
	}
	scale := math.Pow(10, float64(c.MinorUnits))
	// Round half away from zero; truncating would systematically undercharge.
	minor := int64(math.Round(amount * scale))
	if minor <= 0 {
		return 0, ErrAmountRange
	}
	return minor, nil
}

// FromMinorUnits converts an integer amount already in `currency`'s smallest
// unit back to a major-unit float — the inverse of ToMinorUnits.
//
// This is the ONLY trustworthy source for an amount to CREDIT or DEBIT the
// ledger from a payment event (AUDIT-5): amount_minor is what the processor
// actually moved. A client-supplied float is an input to be rounded, not a
// fact to store — trusting it directly lets a client pick a fractional
// top-up that steers the credited amount up to half a cent away from what
// Razorpay actually charged, in whichever direction favors them.
func FromMinorUnits(minor int64, currency string) (float64, error) {
	c, ok := Lookup(currency)
	if !ok {
		return 0, fmt.Errorf("%w: %q", ErrUnsupportedCurrency, currency)
	}
	scale := math.Pow(10, float64(c.MinorUnits))
	return float64(minor) / scale, nil
}

// ---- fixed-rate price derivation (PAY-3) ----

// FixedRateINRPerUSD is the rate the INR price list was derived from, approved
// by the founder on 2026-08-26 and REVIEWED QUARTERLY — deliberately not a live
// rate. A live rate makes shelf prices wobble daily and invoices impossible to
// explain to a customer; a fixed one is a number a human chose and can defend.
//
// The authoritative record (rate, who, when, when it is next due for review)
// lives in the price_basis table, migration 0020. This constant exists so the
// derivation is executable and re-runnable at the next review rather than being
// a set of SQL literals nobody can re-derive.
const FixedRateINRPerUSD = 83.0

// ConvertAtFixedRate converts a base-currency price at an explicit fixed rate
// and rounds to a whole unit of the target currency.
//
// Rounding to whole rupees is a PRICING decision, not an arithmetic detail: the
// founder's anchor figure (Rs 50/hr) is exactly round(0.60 * 83) = round(49.80),
// so this one rule reproduces the number he approved with no special cases. It
// is also what makes a shelf price look like a price — Rs 50, not Rs 49.80.
//
// Caveat worth knowing at the low end: on the cheapest classes a whole rupee is
// a meaningful fraction of the price (at Rs 8/hr it is 12%), so rounding moves
// those by a few percent. See the PAY-3 notes in migration 0020.
func ConvertAtFixedRate(baseAmount, rate float64) float64 {
	if rate <= 0 {
		return 0
	}
	return math.Round(baseAmount * rate)
}

// Format renders an amount for display in its own currency.
func Format(amount float64, currency string) string {
	c, ok := Lookup(currency)
	if !ok {
		return fmt.Sprintf("%.2f %s", amount, Normalize(currency))
	}
	return fmt.Sprintf("%s%.2f", c.Symbol, amount)
}
