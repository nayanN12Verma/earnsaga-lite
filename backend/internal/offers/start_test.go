package offers

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestBuildTrackingURL(t *testing.T) {
	const userID = "86f7761c-3e09-4f01-aade-2a792ff16ce0"
	tests := []struct {
		name     string
		template string
		want     string
	}{
		{
			"all placeholders",
			"https://api-ow.pubscale.com/v2/tracking/click?rid=1&app=2&user_id={your_user_id}&gaid={gaid_for_android}&idfa={idfa_for_ios}",
			"https://api-ow.pubscale.com/v2/tracking/click?rid=1&app=2&user_id=" + userID + "&gaid=&idfa=",
		},
		{
			"user placeholder used twice",
			"https://x.test/?a={your_user_id}&b={your_user_id}",
			"https://x.test/?a=" + userID + "&b=" + userID,
		},
		{"no placeholders", "https://x.test/path", "https://x.test/path"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := BuildTrackingURL(test.template, userID); got != test.want {
				t.Fatalf("BuildTrackingURL() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestBuildTrackingURLEscapesUserID(t *testing.T) {
	got := BuildTrackingURL("https://x.test/?u={your_user_id}", "a&b=c")
	if want := "https://x.test/?u=a%26b%3Dc"; got != want {
		t.Fatalf("BuildTrackingURL() = %q, want %q", got, want)
	}
}

// Integration tests need a real PostgreSQL with migrations applied:
//
//	TEST_DATABASE_URL=postgres://earnsaga:earnsaga_dev_password@localhost:5433/earnsaga?sslmode=disable go test ./...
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

// seedStartFixture creates a throw-away user and offer and removes them afterwards.
func seedStartFixture(t *testing.T, pool *pgxpool.Pool, active bool) (userID string, offerID int64) {
	t.Helper()
	ctx := context.Background()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())

	if err := pool.QueryRow(ctx, `
		INSERT INTO users (google_sub, email, name)
		VALUES ($1, $2, 'Start Test')
		RETURNING id
	`, "test-sub-"+suffix, "start-test-"+suffix+"@example.test").Scan(&userID); err != nil {
		t.Fatalf("insert test user: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO offers (pubscale_offer_id, name, tracking_url, is_active)
		VALUES ($1, 'Start Test Offer', 'https://track.test/click?user_id={your_user_id}&gaid={gaid_for_android}', $2)
		RETURNING id
	`, "test-offer-"+suffix, active).Scan(&offerID); err != nil {
		t.Fatalf("insert test offer: %v", err)
	}

	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM user_offers WHERE user_id = $1`, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM offers WHERE id = $1`, offerID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
	})
	return userID, offerID
}

func countUserOffers(t *testing.T, pool *pgxpool.Pool, userID string, offerID int64) int {
	t.Helper()
	var count int
	if err := pool.QueryRow(context.Background(), `
		SELECT COUNT(*) FROM user_offers WHERE user_id = $1 AND offer_id = $2
	`, userID, offerID).Scan(&count); err != nil {
		t.Fatalf("count user_offers: %v", err)
	}
	return count
}

func TestStartOfferIsIdempotent(t *testing.T) {
	pool := testPool(t)
	userID, offerID := seedStartFixture(t, pool, true)
	service := NewStartService(pool)
	ctx := context.Background()

	first, err := service.Start(ctx, userID, offerID)
	if err != nil {
		t.Fatalf("first start: %v", err)
	}
	if first.AlreadyStarted || first.Status != "in_progress" {
		t.Fatalf("first start = %+v, want new in_progress", first)
	}
	wantURL := "https://track.test/click?user_id=" + userID + "&gaid="
	if first.TrackingURL != wantURL {
		t.Fatalf("tracking url = %q, want %q", first.TrackingURL, wantURL)
	}

	second, err := service.Start(ctx, userID, offerID)
	if err != nil {
		t.Fatalf("second start must not fail: %v", err)
	}
	if !second.AlreadyStarted || second.TrackingURL != first.TrackingURL || !second.StartedAt.Equal(first.StartedAt) {
		t.Fatalf("second start = %+v, want same state as %+v with already_started", second, first)
	}
	if got := countUserOffers(t, pool, userID, offerID); got != 1 {
		t.Fatalf("user_offers rows = %d, want 1", got)
	}
}

func TestStartOfferConcurrentRequestsCreateOneRow(t *testing.T) {
	pool := testPool(t)
	userID, offerID := seedStartFixture(t, pool, true)
	service := NewStartService(pool)

	const requests = 20
	var wg sync.WaitGroup
	results := make([]StartResult, requests)
	errs := make([]error, requests)
	for i := 0; i < requests; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = service.Start(context.Background(), userID, offerID)
		}(i)
	}
	wg.Wait()

	created := 0
	for i := 0; i < requests; i++ {
		if errs[i] != nil {
			t.Fatalf("request %d failed: %v", i, errs[i])
		}
		if !results[i].AlreadyStarted {
			created++
		}
		if results[i].TrackingURL != results[0].TrackingURL {
			t.Fatalf("request %d returned a different tracking url", i)
		}
	}
	if created != 1 {
		t.Fatalf("%d requests reported creating the row, want exactly 1", created)
	}
	if got := countUserOffers(t, pool, userID, offerID); got != 1 {
		t.Fatalf("user_offers rows = %d, want 1", got)
	}
}

func TestStartOfferErrors(t *testing.T) {
	pool := testPool(t)
	service := NewStartService(pool)
	ctx := context.Background()

	userID, inactiveOffer := seedStartFixture(t, pool, false)
	if _, err := service.Start(ctx, userID, inactiveOffer); !errors.Is(err, ErrOfferUnavailable) {
		t.Fatalf("inactive offer error = %v, want ErrOfferUnavailable", err)
	}
	if _, err := service.Start(ctx, userID, 999999999); !errors.Is(err, ErrOfferNotFound) {
		t.Fatalf("missing offer error = %v, want ErrOfferNotFound", err)
	}
	if got := countUserOffers(t, pool, userID, inactiveOffer); got != 0 {
		t.Fatalf("failed starts must not create rows, got %d", got)
	}
}

func TestStartedOfferStaysVisibleAfterDeactivation(t *testing.T) {
	pool := testPool(t)
	userID, offerID := seedStartFixture(t, pool, true)
	ctx := context.Background()

	if _, err := NewStartService(pool).Start(ctx, userID, offerID); err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE offers SET is_active = FALSE WHERE id = $1`, offerID); err != nil {
		t.Fatalf("deactivate: %v", err)
	}

	// A repeat start still returns the saved state, not an error.
	again, err := NewStartService(pool).Start(ctx, userID, offerID)
	if err != nil || !again.AlreadyStarted {
		t.Fatalf("repeat start after deactivation = %+v, %v", again, err)
	}
	// And the details page still works for this user.
	detail, err := NewDetailService(pool).Get(ctx, userID, offerID)
	if err != nil || detail.Status != "in_progress" {
		t.Fatalf("detail after deactivation = %+v, %v", detail, err)
	}
}
