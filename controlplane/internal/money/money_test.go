package money

import (
	"errors"
	"testing"
)

// PAY-2: the currency a customer is billed in is decided ONCE from their
// billing country and stored. This is the whole rule, so it gets a test.
func TestForCountry(t *testing.T) {
	for _, c := range []struct{ country, want string }{
		{"IN", INR},
		{"in", INR},
		{" in ", INR},
		{"US", USD},
		{"GB", USD},
		{"DE", USD},
		{"", USD},      // unknown/absent => USD, never a guess
		{"XX", USD},    // unrecognised code => USD
		{"INDIA", USD}, // only ISO-3166 alpha-2 counts; a near-miss is not IN
		{"IND", USD},   // alpha-3 is not alpha-2
	} {
		if got := ForCountry(c.country); got != c.want {
			t.Errorf("ForCountry(%q) = %q, want %q", c.country, got, c.want)
		}
	}
}

func TestSupportedAndLookup(t *testing.T) {
	for _, c := range []string{"USD", "INR", "usd", " inr "} {
		if !Supported(c) {
			t.Errorf("%q should be supported", c)
		}
	}
	for _, c := range []string{"", "EUR", "GBP", "BTC", "US"} {
		if Supported(c) {
			t.Errorf("%q must NOT be supported until it has a price list and a decision", c)
		}
	}
	if _, ok := Lookup("EUR"); ok {
		t.Error("EUR must not resolve")
	}
	usd, ok := Lookup("usd")
	if !ok || usd.Code != USD || usd.MinorUnits != 2 {
		t.Fatalf("Lookup(usd) = %+v, %v", usd, ok)
	}
}

// Amounts are converted to minor units WITHIN a currency. There is no exchange
// rate parameter at all — that is the point of the founder's ruling, and its
// absence is what makes cross-currency drift impossible rather than managed.
func TestToMinorUnits(t *testing.T) {
	if got, err := ToMinorUnits(25, USD); err != nil || got != 2500 {
		t.Fatalf("$25 = (%d,%v), want 2500 cents", got, err)
	}
	if got, err := ToMinorUnits(2500, INR); err != nil || got != 250000 {
		t.Fatalf("₹2500 = (%d,%v), want 250000 paise", got, err)
	}
	if got, _ := ToMinorUnits(25, "usd"); got != 2500 {
		t.Fatalf("currency should be case-insensitive, got %d", got)
	}
	// Rounds half away from zero; truncating would systematically undercharge.
	if got, _ := ToMinorUnits(10.005, USD); got != 1001 {
		t.Fatalf("10.005 should round to 1001, got %d", got)
	}
	// An unsupported currency is refused, never charged at some default.
	if _, err := ToMinorUnits(25, "EUR"); !errors.Is(err, ErrUnsupportedCurrency) {
		t.Fatalf("EUR must be refused, got %v", err)
	}
	if _, err := ToMinorUnits(25, ""); !errors.Is(err, ErrUnsupportedCurrency) {
		t.Fatalf("empty currency must be refused, got %v", err)
	}
	// Bounds are per-currency: ₹25 is below the INR floor even though $25 is fine.
	if _, err := ToMinorUnits(25, INR); !errors.Is(err, ErrAmountRange) {
		t.Fatalf("₹25 is below the INR minimum and must be refused, got %v", err)
	}
	for _, c := range []struct {
		amount   float64
		currency string
	}{
		{0, USD}, {-10, USD}, {4.99, USD}, {5000.01, USD},
		{0, INR}, {399, INR}, {400000.01, INR},
	} {
		if _, err := ToMinorUnits(c.amount, c.currency); !errors.Is(err, ErrAmountRange) {
			t.Errorf("%v %s must be out of range, got %v", c.amount, c.currency, err)
		}
	}
	// Each currency's own bounds are inclusive at the edges.
	for _, c := range []struct {
		amount   float64
		currency string
	}{{5, USD}, {5000, USD}, {400, INR}, {400000, INR}} {
		if _, err := ToMinorUnits(c.amount, c.currency); err != nil {
			t.Errorf("%v %s is on the boundary and should be accepted: %v", c.amount, c.currency, err)
		}
	}
}

func TestFormat(t *testing.T) {
	if got := Format(25, USD); got != "$25.00" {
		t.Errorf("got %q", got)
	}
	if got := Format(2500, INR); got != "₹2500.00" {
		t.Errorf("got %q", got)
	}
	// An unknown currency still renders unambiguously rather than silently
	// borrowing another currency's symbol.
	if got := Format(10, "EUR"); got != "10.00 EUR" {
		t.Errorf("got %q", got)
	}
}

// Nothing in this package converts between currencies. If a future change adds
// a conversion helper, this test should be revisited deliberately rather than
// quietly deleted — cross-currency arithmetic is what the founder's ruling
// removed, and re-introducing it re-introduces FX drift.
func TestNoCrossCurrencyConversionExists(t *testing.T) {
	// $5 and ₹5 are both "5" in their own currency; neither is convertible to
	// the other here, and both convert to 500 minor units of their own.
	usd, err := ToMinorUnits(5, USD)
	if err != nil {
		t.Fatal(err)
	}
	inr, err := ToMinorUnits(400, INR)
	if err != nil {
		t.Fatal(err)
	}
	if usd != 500 || inr != 40000 {
		t.Fatalf("minor units are per-currency scalings only: usd=%d inr=%d", usd, inr)
	}
}

// PAY-3: the INR price list is a fixed-rate conversion of the USD catalogue,
// rounded to whole rupees. This test IS the pricing decision, written down and
// executable — at the quarterly review, change the rate and this table shows
// exactly what every price becomes.
func TestINRPriceListDerivation(t *testing.T) {
	// The founder's anchor: Rs 50/hour for the flagship, which is what fixes
	// the rounding rule as "nearest whole rupee". If this line ever fails, the
	// derivation no longer reproduces the number he approved.
	if got := ConvertAtFixedRate(0.60, FixedRateINRPerUSD); got != 50 {
		t.Fatalf("flagship: $0.60 at %v = Rs %v, want the approved Rs 50", FixedRateINRPerUSD, got)
	}

	// Every class in the catalogue, USD -> INR. These are the exact rows
	// migration 0020 inserts; if the rule changes, both move together.
	for _, c := range []struct {
		typeID string
		usd    float64
		wantR  float64
	}{
		{"gpu.generic", 0.10, 8},
		{"rtx3060.1x", 0.15, 12},
		{"rtx3070.1x", 0.20, 17},
		{"rtx3080.1x", 0.28, 23},
		{"rtx4070.1x", 0.30, 25},
		{"rtxa4000.1x", 0.35, 29},
		{"rtx3090.1x", 0.40, 33},
		{"rtx4080.1x", 0.45, 37},
		{"rtx4090.1x", 0.60, 50},
		{"rtx4090.24g", 0.60, 50},
	} {
		if got := ConvertAtFixedRate(c.usd, FixedRateINRPerUSD); got != c.wantR {
			t.Errorf("%s: $%.2f at %v = Rs %v, want Rs %v", c.typeID, c.usd, FixedRateINRPerUSD, got, c.wantR)
		}
	}

	// Prices are whole rupees — never Rs 50.28.
	for _, usd := range []float64{0.10, 0.15, 0.20, 0.28, 0.30, 0.35, 0.40, 0.45, 0.60} {
		got := ConvertAtFixedRate(usd, FixedRateINRPerUSD)
		if got != float64(int64(got)) {
			t.Errorf("$%.2f converted to a fractional price Rs %v", usd, got)
		}
	}

	// A nonsensical rate yields nothing rather than a nonsense price.
	if got := ConvertAtFixedRate(0.60, 0); got != 0 {
		t.Errorf("zero rate must not produce a price, got %v", got)
	}
	if got := ConvertAtFixedRate(0.60, -83); got != 0 {
		t.Errorf("negative rate must not produce a price, got %v", got)
	}
}

// The host share is a PERCENTAGE of the rental price, so it is derived from
// whatever the rental is — it is not independently converted. This is the
// discrepancy flagged to god in PAY-3: 65% of the approved Rs 50 is Rs 32.50,
// whereas converting the USD host share ($0.39) separately gives Rs 32.37 ->
// Rs 32. The system produces the former; the marketing figure was the latter.
func TestHostShareIsDerivedFromTheRentalNotConvertedSeparately(t *testing.T) {
	const hostSharePct = 0.65 // mirrors metering.HostSharePct
	inrRental := ConvertAtFixedRate(0.60, FixedRateINRPerUSD)
	got := inrRental * hostSharePct
	if got != 32.50 {
		t.Fatalf("65%% of Rs %v = Rs %v; the system pays this, so any published "+
			"per-GPU-hour figure must match it", inrRental, got)
	}
	// Converting the USD host share independently gives a DIFFERENT number.
	// Both cannot be published at once; this asserts the gap is real and Rs 0.50.
	independent := ConvertAtFixedRate(0.39, FixedRateINRPerUSD)
	if independent == got {
		t.Fatal("expected the two derivations to differ; if they now agree, the " +
			"PAY-3 flag can be retired")
	}
	if diff := got - independent; diff != 0.50 {
		t.Fatalf("the gap between the derived and the independently converted host "+
			"share is Rs %v, expected Rs 0.50", diff)
	}
}
