package callbacks

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestNormalizeValueUsesIntegerPartForSignature(t *testing.T) {
	tests := []struct {
		value, amount, integer string
	}{
		{"100.1234", "100.1234", "100"},
		{"9.99", "9.99", "9"},
		{"0.5000", "0.5", "0"},
		{"0012.3400", "12.34", "12"},
	}
	for _, test := range tests {
		amount, integer, err := normalizeValue(test.value)
		if err != nil || amount != test.amount || integer != test.integer {
			t.Fatalf("normalizeValue(%q) = %q, %q, %v; want %q, %q", test.value, amount, integer, err, test.amount, test.integer)
		}
	}
	for _, value := range []string{"", "0", "0.000", "-1", "abc", "1e2"} {
		if _, _, err := normalizeValue(value); err == nil {
			t.Errorf("normalizeValue(%q) should reject it", value)
		}
	}
}

func TestSignatureUsesSecretDotsAndTruncatedIntegerValue(t *testing.T) {
	// This is MD5("secret.user-1.100.token-1").
	const want = "1835ae46b910e3feaaae4055ce67dfe4"
	if got := Signature("secret", "user-1", "100", "token-1"); got != want {
		t.Fatalf("Signature() = %q, want %q", got, want)
	}
	if !verifySignature("secret", "user-1", "100", "token-1", want) {
		t.Fatal("verifySignature rejected the expected signature")
	}
	if verifySignature("secret", "user-1", "100", "token-1", "00000000000000000000000000000000") {
		t.Fatal("verifySignature accepted an invalid signature")
	}
}

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping database integration test")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatalf("connect to test database: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

type callbackFixture struct {
	pool    *pgxpool.Pool
	userID  string
	offerID int64
	goalID  int64
	token   string
}

func seedFixture(t *testing.T, pool *pgxpool.Pool) callbackFixture {
	t.Helper()
	ctx := context.Background()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	var fixture callbackFixture
	if err := pool.QueryRow(ctx, `
		INSERT INTO users (google_sub, email, name)
		VALUES ($1, $2, 'Callback Test')
		RETURNING id
	`, "callback-sub-"+suffix, "callback-"+suffix+"@example.test").Scan(&fixture.userID); err != nil {
		t.Fatalf("insert callback user: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO offers (pubscale_offer_id, name, tracking_url, is_active)
		VALUES ($1, 'Callback Test Offer', 'https://track.test/?u={your_user_id}', TRUE)
		RETURNING id
	`, "callback-offer-"+suffix).Scan(&fixture.offerID); err != nil {
		t.Fatalf("insert callback offer: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO offer_goals (offer_id, pubscale_goal_id, goal_value, title, reward_coins)
		VALUES ($1, $2, 'goal-1', 'Complete the test', 100)
		RETURNING id
	`, fixture.offerID, "callback-goal-"+suffix).Scan(&fixture.goalID); err != nil {
		t.Fatalf("insert callback goal: %v", err)
	}
	fixture.token = "callback-token-" + suffix
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM user_goal_progress WHERE user_id = $1`, fixture.userID)
		_, _ = pool.Exec(ctx, `DELETE FROM user_offers WHERE user_id = $1`, fixture.userID)
		_, _ = pool.Exec(ctx, `DELETE FROM transactions WHERE user_id = $1`, fixture.userID)
		_, _ = pool.Exec(ctx, `DELETE FROM s2s_callback_logs WHERE user_id = $1`, fixture.userID)
		_, _ = pool.Exec(ctx, `DELETE FROM offer_goals WHERE offer_id = $1`, fixture.offerID)
		_, _ = pool.Exec(ctx, `DELETE FROM offers WHERE id = $1`, fixture.offerID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, fixture.userID)
	})
	return fixture
}

func callbackRequest(fixture callbackFixture, secret, token, value string) *http.Request {
	_, integerValue, err := normalizeValue(value)
	if err != nil {
		panic(err)
	}
	signature := Signature(secret, fixture.userID, integerValue, token)
	target := "/api/callbacks/pubscale?user_id=" + fixture.userID +
		"&value=" + value + "&token=" + token + "&signature=" + signature +
		"&offer_id=" + fmt.Sprint(fixture.offerID) + "&goal_value=goal-1"
	request := httptest.NewRequest(http.MethodGet, target, nil)
	request.RemoteAddr = "34.100.236.68:1234"
	return request
}

func TestCallbackCreditsWalletGoalAndIsIdempotent(t *testing.T) {
	pool := testPool(t)
	fixture := seedFixture(t, pool)
	service := NewService(pool, Config{Secret: "callback-secret"})

	first := httptest.NewRecorder()
	service.Handler().ServeHTTP(first, callbackRequest(fixture, "callback-secret", fixture.token, "9.99"))
	if first.Code != http.StatusOK {
		t.Fatalf("first callback status = %d, body = %s", first.Code, first.Body.String())
	}
	second := httptest.NewRecorder()
	service.Handler().ServeHTTP(second, callbackRequest(fixture, "callback-secret", fixture.token, "9.99"))
	if second.Code != http.StatusOK || second.Body.String() == first.Body.String() {
		t.Fatalf("duplicate callback = %d %s; first = %d %s", second.Code, second.Body.String(), first.Code, first.Body.String())
	}

	var balance float64
	if err := pool.QueryRow(context.Background(), `SELECT balance FROM wallets WHERE user_id = $1`, fixture.userID).Scan(&balance); err != nil {
		t.Fatalf("read wallet: %v", err)
	}
	if balance != 9.99 {
		t.Fatalf("balance = %v, want 9.99", balance)
	}
	var transactions, progress int
	_ = pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM transactions WHERE user_id = $1`, fixture.userID).Scan(&transactions)
	_ = pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM user_goal_progress WHERE user_id = $1`, fixture.userID).Scan(&progress)
	if transactions != 1 || progress != 1 {
		t.Fatalf("transactions = %d, progress = %d; want 1, 1", transactions, progress)
	}
}

func TestCallbackRejectsBadSignatureAndUnknownUser(t *testing.T) {
	pool := testPool(t)
	fixture := seedFixture(t, pool)
	service := NewService(pool, Config{Secret: "callback-secret"})

	request := callbackRequest(fixture, "callback-secret", fixture.token, "10")
	query := request.URL.Query()
	query.Set("signature", "00000000000000000000000000000000")
	request.URL.RawQuery = query.Encode()
	response := httptest.NewRecorder()
	service.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("bad signature status = %d, want 403", response.Code)
	}

	unknown := callbackRequest(fixture, "callback-secret", "unknown-token", "10")
	unknown.URL.RawQuery = "user_id=00000000-0000-0000-0000-000000000000&value=10&token=unknown-token&signature=" +
		Signature("callback-secret", "00000000-0000-0000-0000-000000000000", "10", "unknown-token")
	response = httptest.NewRecorder()
	service.Handler().ServeHTTP(response, unknown)
	if response.Code != http.StatusNotFound {
		t.Fatalf("unknown user status = %d, want 404", response.Code)
	}
}

func TestCallbackConcurrentSameTokenCreditsOnce(t *testing.T) {
	pool := testPool(t)
	fixture := seedFixture(t, pool)
	service := NewService(pool, Config{Secret: "callback-secret"})
	const calls = 10
	var wg sync.WaitGroup
	responses := make([]int, calls)
	for i := 0; i < calls; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			recorder := httptest.NewRecorder()
			service.Handler().ServeHTTP(recorder, callbackRequest(fixture, "callback-secret", fixture.token, "5"))
			responses[index] = recorder.Code
		}(i)
	}
	wg.Wait()
	for index, status := range responses {
		if status != http.StatusOK {
			t.Fatalf("concurrent callback %d status = %d, want 200", index, status)
		}
	}
	var balance float64
	if err := pool.QueryRow(context.Background(), `SELECT balance FROM wallets WHERE user_id = $1`, fixture.userID).Scan(&balance); err != nil {
		t.Fatalf("read concurrent wallet: %v", err)
	}
	if balance != 5 {
		t.Fatalf("concurrent balance = %v, want 5", balance)
	}
}
