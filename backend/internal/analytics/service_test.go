package analytics

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestValidateEvent(t *testing.T) {
	offerID := int64(42)
	valid := EventRequest{
		EventType: "impression",
		OfferID:   &offerID,
		UserID:    "user",
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
	}
	if _, err := validateEvent(valid); err != nil {
		t.Fatalf("valid event rejected: %v", err)
	}
	tests := []EventRequest{
		{EventType: "unknown", OfferID: &offerID, Timestamp: valid.Timestamp},
		{EventType: "impression", Timestamp: valid.Timestamp},
		{EventType: "click", OfferID: &offerID, Timestamp: time.Now().Add(-48 * time.Hour).Format(time.RFC3339)},
		{EventType: "page_view", Timestamp: time.Now().Add(10 * time.Minute).Format(time.RFC3339)},
	}
	for _, test := range tests {
		if _, err := validateEvent(test); err == nil {
			t.Errorf("invalid event %+v was accepted", test)
		}
	}
}

func TestParseFilters(t *testing.T) {
	request := httptest.NewRequest("GET", "/admin/analytics?from=2026-12-01&to=2026-12-06&group_by=offer&offer_ids=12,34", nil)
	from, to, groupBy, offerIDs, err := parseFilters(request)
	if err != nil {
		t.Fatalf("parseFilters: %v", err)
	}
	if from.Format("2006-01-02") != "2026-12-01" || to.Format("2006-01-02") != "2026-12-07" ||
		groupBy != "offer" || len(offerIDs) != 2 || offerIDs[1] != 34 {
		t.Fatalf("parsed filters = %s, %s, %s, %v", from, to, groupBy, offerIDs)
	}
}

func analyticsTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping analytics integration test")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestAggregateMetricsAndFilters(t *testing.T) {
	pool := analyticsTestPool(t)
	ctx := context.Background()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	var userID string
	var offerID int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO users (google_sub, email, name)
		VALUES ($1, $2, 'Analytics Test')
		RETURNING id
	`, "analytics-sub-"+suffix, "analytics-"+suffix+"@example.test").Scan(&userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO offers (pubscale_offer_id, name, tracking_url, is_active)
		VALUES ($1, 'Analytics Test Offer', 'https://track.test', TRUE)
		RETURNING id
	`, "analytics-offer-"+suffix).Scan(&offerID); err != nil {
		t.Fatalf("insert offer: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM events WHERE user_id = $1`, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM transactions WHERE user_id = $1`, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM wallets WHERE user_id = $1`, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM offers WHERE id = $1`, offerID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
	})

	now := time.Now().UTC().Truncate(time.Second)
	for _, eventType := range []string{"impression", "impression", "click", "page_view"} {
		if _, err := pool.Exec(ctx, `
			INSERT INTO events (event_type, offer_id, user_id, occurred_at)
			VALUES ($1, $2, $3, $4)
		`, eventType, offerID, userID, now); err != nil {
			t.Fatalf("insert event: %v", err)
		}
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO transactions (user_id, amount, offer_id, callback_token, description)
		VALUES ($1, 12.5, $2, $3, 'analytics reward')
	`, userID, offerID, "analytics-token-"+suffix); err != nil {
		t.Fatalf("insert transaction: %v", err)
	}

	service := NewService(pool)
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 1)
	result, err := service.Aggregate(ctx, from, to, "date,offer", []int64{offerID})
	if err != nil {
		t.Fatalf("aggregate: %v", err)
	}
	if len(result.Rows) != 1 {
		t.Fatalf("rows = %+v, want one row", result.Rows)
	}
	row := result.Rows[0]
	if row.Impressions != 2 || row.Clicks != 1 || row.Revenue != 12.5 || row.DAU != 1 || row.OfferName != "Analytics Test Offer" {
		t.Fatalf("row = %+v", row)
	}
	if result.Totals.Impressions != 2 || result.Totals.Clicks != 1 || result.Totals.Revenue != 12.5 || result.Totals.DAU != 1 {
		t.Fatalf("totals = %+v", result.Totals)
	}
}
