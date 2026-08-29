// PAY-2 dual currency. The rules themselves are proven DB-free in
// controlplane/internal/money; these cover what only a database can show — that
// the currency is stored at signup, that a currency with no price list sells
// nothing, and that the schema itself refuses a cross-currency credit.
package e2e

import (
	"context"
	"testing"
)

// Currency is decided once at signup from the billing country and stored.
func TestBillingCurrencyFromCountryAtSignup(t *testing.T) {
	e := startEnv(t)
	ctx := context.Background()

	for _, c := range []struct{ email, country, want string }{
		{"in@e2e.test", "IN", "INR"},
		{"us@e2e.test", "US", "USD"},
		{"none@e2e.test", "", "USD"}, // absent => USD, never a guess
	} {
		if s := e.do("POST", "/v1/auth/signup", map[string]string{
			"email": c.email, "password": "a-very-long-password", "billing_country": c.country,
		}, nil, ""); s != 201 {
			t.Fatalf("signup %s: %d", c.email, s)
		}
		var got string
		if err := e.st.Pool.QueryRow(ctx,
			`SELECT billing_currency FROM accounts WHERE email=$1`, c.email).Scan(&got); err != nil {
			t.Fatalf("lookup %s: %v", c.email, err)
		}
		if got != c.want {
			t.Errorf("country %q => currency %q, want %q", c.country, got, c.want)
		}
	}
}

// A currency with no price list sells nothing. The INR list is populated as of
// migration 0020, so this removes it to prove the guard still holds — filling
// the table was not allowed to relax the behaviour that made an empty table
// safe. A customer must never be shown a price that does not exist for them.
func TestNoPriceListMeansNothingToSell(t *testing.T) {
	e := startEnv(t)
	e.sql(`DELETE FROM instance_type_prices WHERE currency='INR'`)

	// USD account: the seeded USD price list makes types visible and priced.
	if s := e.do("POST", "/v1/auth/signup", map[string]string{
		"email": "us@e2e.test", "password": "a-very-long-password", "billing_country": "US"}, nil, ""); s != 201 {
		t.Fatal("signup us")
	}
	e.verifyLastEmail()
	var usTypes []struct {
		ID        string  `json:"id"`
		PriceHour float64 `json:"price_hour"`
		Currency  string  `json:"currency"`
	}
	if s := e.do("GET", "/v1/instance-types", nil, &usTypes, ""); s != 200 {
		t.Fatalf("us instance-types: %d", s)
	}
	if len(usTypes) == 0 {
		t.Fatal("USD account should see priced instance types")
	}
	for _, ty := range usTypes {
		if ty.Currency != "USD" || ty.PriceHour <= 0 {
			t.Fatalf("USD type quoted wrong: %+v", ty)
		}
	}

	// INR account: no INR price list yet, so nothing is purchasable.
	if s := e.do("POST", "/v1/auth/signup", map[string]string{
		"email": "in@e2e.test", "password": "a-very-long-password", "billing_country": "IN"}, nil, ""); s != 201 {
		t.Fatal("signup in")
	}
	e.verifyLastEmail()
	var inTypes []map[string]any
	if s := e.do("GET", "/v1/instance-types", nil, &inTypes, ""); s != 200 {
		t.Fatalf("in instance-types: %d", s)
	}
	if len(inTypes) != 0 {
		t.Fatalf("INR account must see NO types until INR prices exist, got %d", len(inTypes))
	}
}

// The INR customer sees the number a human set, verbatim — never a converted
// USD one computed at request time. Starts from an emptied INR list so the
// admin path itself is exercised rather than the migration's seed.
func TestAdminSetsINRPriceAndItIsQuotedVerbatim(t *testing.T) {
	e := startEnv(t)
	e.sql(`DELETE FROM instance_type_prices WHERE currency='INR'`)

	if s := e.do("POST", "/v1/auth/signup", map[string]string{
		"email": "boss@e2e.test", "password": "a-very-long-password", "billing_country": "US"}, nil, ""); s != 201 {
		t.Fatal("signup boss")
	}
	e.verifyLastEmail()
	e.sql(`UPDATE accounts SET is_admin=true, role='admin' WHERE email='boss@e2e.test'`)
	if s := e.do("POST", "/v1/auth/login", map[string]string{
		"email": "boss@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 200 {
		t.Fatal("login boss")
	}
	// Missing INR prices are reported as the go-live checklist.
	var prices struct {
		Missing map[string][]string `json:"missing_prices"`
	}
	if s := e.do("GET", "/v1/admin/prices", nil, &prices, ""); s != 200 {
		t.Fatalf("admin prices: %d", s)
	}
	if len(prices.Missing["INR"]) == 0 {
		t.Fatal("INR should be listed as missing prices before any are set")
	}
	const inrPrice = 49.5
	if s := e.do("PUT", "/v1/admin/prices", map[string]any{
		"instance_type": "rtx4090.1x", "currency": "INR", "price_hour": inrPrice}, nil, ""); s != 200 {
		t.Fatalf("set INR price: %d", s)
	}
	// An unsupported currency is refused rather than stored.
	if s := e.do("PUT", "/v1/admin/prices", map[string]any{
		"instance_type": "rtx4090.1x", "currency": "EUR", "price_hour": 10.0}, nil, ""); s != 422 {
		t.Fatalf("EUR price must be 422, got %d", s)
	}

	// The INR customer is quoted the number the founder set, verbatim.
	if s := e.do("POST", "/v1/auth/signup", map[string]string{
		"email": "in@e2e.test", "password": "a-very-long-password", "billing_country": "IN"}, nil, ""); s != 201 {
		t.Fatal("signup in")
	}
	e.verifyLastEmail()
	var inTypes []struct {
		ID        string  `json:"id"`
		PriceHour float64 `json:"price_hour"`
		Currency  string  `json:"currency"`
	}
	if s := e.do("GET", "/v1/instance-types", nil, &inTypes, ""); s != 200 {
		t.Fatalf("in instance-types: %d", s)
	}
	if len(inTypes) != 1 || inTypes[0].Currency != "INR" || inTypes[0].PriceHour != inrPrice {
		t.Fatalf("INR customer must be quoted %v INR verbatim, got %+v", inrPrice, inTypes)
	}
}

// THE GUARD: the database itself refuses a credit in a currency that is not the
// account's. This is the "charged in one currency, credited in another" bug,
// made impossible by construction rather than by a code comment.
func TestSchemaRefusesCrossCurrencyCredit(t *testing.T) {
	e := startEnv(t)
	ctx := context.Background()

	if s := e.do("POST", "/v1/auth/signup", map[string]string{
		"email": "in@e2e.test", "password": "a-very-long-password", "billing_country": "IN"}, nil, ""); s != 201 {
		t.Fatal("signup")
	}
	var acct string
	if err := e.st.Pool.QueryRow(ctx, `SELECT id::text FROM accounts WHERE email='in@e2e.test'`).Scan(&acct); err != nil {
		t.Fatal(err)
	}

	// Matching currency: accepted.
	if _, err := e.st.Pool.Exec(ctx, `INSERT INTO account_credits (id, account_id, amount_usd, reason, currency)
		VALUES (gen_random_uuid(), $1, 100, 'test', 'INR')`, acct); err != nil {
		t.Fatalf("same-currency credit should be accepted: %v", err)
	}
	// Mismatched currency: refused by the foreign key, not by application code.
	if _, err := e.st.Pool.Exec(ctx, `INSERT INTO account_credits (id, account_id, amount_usd, reason, currency)
		VALUES (gen_random_uuid(), $1, 100, 'test', 'USD')`, acct); err == nil {
		t.Fatal("a USD credit on an INR account MUST be rejected by the database")
	}
	// Same guard on the payments side.
	if _, err := e.st.Pool.Exec(ctx, `INSERT INTO payments
		(id, account_id, order_id, amount_usd, amount_minor, currency, status)
		VALUES (gen_random_uuid(), $1, 'order_x', 100, 10000, 'USD', 'CREATED')`, acct); err == nil {
		t.Fatal("a USD payment on an INR account MUST be rejected by the database")
	}
}

// PAY-3: the INR price list shipped in migration 0020 is complete and carries
// the founder's approved numbers. If a future instance type is added without an
// INR price, this fails — which is the point: a half-filled list silently makes
// that class unsellable in India.
func TestINRPriceListIsCompleteAndApproved(t *testing.T) {
	e := startEnv(t)
	ctx := context.Background()

	// Every instance type has an INR price.
	var unpriced []string
	rows, err := e.st.Pool.Query(ctx, `SELECT t.id FROM instance_types t
		WHERE NOT EXISTS (SELECT 1 FROM instance_type_prices p
		                  WHERE p.instance_type_id=t.id AND p.currency='INR')`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		unpriced = append(unpriced, id)
	}
	rows.Close()
	if len(unpriced) > 0 {
		t.Fatalf("instance types with no INR price (unsellable in India): %v", unpriced)
	}

	// The founder's anchor figure, exactly.
	var flagship float64
	if err := e.st.Pool.QueryRow(ctx, `SELECT price_hour::float8 FROM instance_type_prices
		WHERE instance_type_id='rtx4090.1x' AND currency='INR'`).Scan(&flagship); err != nil {
		t.Fatal(err)
	}
	if flagship != 50 {
		t.Fatalf("flagship INR price is Rs %v, want the approved Rs 50", flagship)
	}

	// Every INR price is a whole rupee — no Rs 50.28 on the shelf.
	var fractional int
	if err := e.st.Pool.QueryRow(ctx, `SELECT count(*) FROM instance_type_prices
		WHERE currency='INR' AND price_hour <> round(price_hour)`).Scan(&fractional); err != nil {
		t.Fatal(err)
	}
	if fractional != 0 {
		t.Fatalf("%d INR prices are not whole rupees", fractional)
	}

	// The basis is recorded, or the quarterly review has nothing to review.
	var rate float64
	var rounding, setBy string
	if err := e.st.Pool.QueryRow(ctx, `SELECT rate::float8, rounding, set_by
		FROM price_basis WHERE currency='INR'`).Scan(&rate, &rounding, &setBy); err != nil {
		t.Fatalf("INR price basis must be recorded: %v", err)
	}
	if rate != 83 {
		t.Errorf("recorded rate is %v, want the approved 83", rate)
	}
	if rounding == "" || setBy == "" {
		t.Error("the basis must say how it was rounded and who set it")
	}

	// An INR customer now sees the full catalogue, priced in rupees.
	if s := e.do("POST", "/v1/auth/signup", map[string]string{
		"email": "in@e2e.test", "password": "a-very-long-password", "billing_country": "IN"}, nil, ""); s != 201 {
		t.Fatal("signup in")
	}
	e.verifyLastEmail()
	var inTypes []struct {
		ID        string  `json:"id"`
		PriceHour float64 `json:"price_hour"`
		Currency  string  `json:"currency"`
	}
	if s := e.do("GET", "/v1/instance-types", nil, &inTypes, ""); s != 200 {
		t.Fatalf("in instance-types: %d", s)
	}
	if len(inTypes) == 0 {
		t.Fatal("INR account must now see a populated catalogue")
	}
	for _, ty := range inTypes {
		if ty.Currency != "INR" || ty.PriceHour <= 0 {
			t.Fatalf("INR type quoted wrong: %+v", ty)
		}
	}
}
