package offers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/pubscale"
)

func fakeFeedOffer(id, name, goalID, goalTitle string) map[string]any {
	return map[string]any{
		"id":        id,
		"name":      name,
		"os":        "web",
		"trk_url":   "https://track.test/click?u={your_user_id}",
		"pyt":       map[string]any{"cur": "USD", "amt": 1.0},
		"inapp_pyt": map[string]any{"cur": "Coin", "amt": 100.0},
		"gls": []map[string]any{{
			"id": goalID, "gl_val": "gv-" + goalID, "ttl": goalTitle, "instr": "Do it",
			"pyt":       map[string]any{"cur": "USD", "amt": 1.0},
			"inapp_pyt": map[string]any{"cur": "Coin", "amt": 100.0},
			"ord":       1,
		}},
	}
}

// TestResyncUpdatesWithoutDuplicatesAndDeactivatesMissing proves PDF feature 2:
// a second sync updates existing offers (no duplicates) and offers that left the
// feed are soft-deactivated, not deleted.
//
// The sync deactivates every offer that is not in the feed, so this test records
// which rows were active and restores them afterwards (a dev database keeps its
// real offers; CI uses a fresh database).
func TestResyncUpdatesWithoutDuplicatesAndDeactivatesMissing(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping database integration test")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect database: %v", err)
	}
	t.Cleanup(db.Close)

	var activeOffers, activeGoals []int64
	collect := func(query string) []int64 {
		rows, err := db.Query(ctx, query)
		if err != nil {
			t.Fatalf("snapshot: %v", err)
		}
		defer rows.Close()
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				t.Fatalf("scan: %v", err)
			}
			ids = append(ids, id)
		}
		return ids
	}
	activeOffers = collect(`SELECT id FROM offers WHERE is_active`)
	activeGoals = collect(`SELECT id FROM offer_goals WHERE is_active`)

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	idA, idB := "resync-A-"+suffix, "resync-B-"+suffix
	t.Cleanup(func() {
		_, _ = db.Exec(ctx, `DELETE FROM offer_goals WHERE offer_id IN (SELECT id FROM offers WHERE pubscale_offer_id = ANY($1))`, []string{idA, idB})
		_, _ = db.Exec(ctx, `DELETE FROM offers WHERE pubscale_offer_id = ANY($1)`, []string{idA, idB})
		_, _ = db.Exec(ctx, `UPDATE offers SET is_active = TRUE WHERE id = ANY($1)`, activeOffers)
		_, _ = db.Exec(ctx, `UPDATE offer_goals SET is_active = TRUE WHERE id = ANY($1)`, activeGoals)
	})

	var round atomic.Int32
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var offers []map[string]any
		if round.Load() == 1 {
			offers = []map[string]any{
				fakeFeedOffer(idA, "Original name", "goal-a-"+suffix, "Original goal"),
				fakeFeedOffer(idB, "Second offer", "goal-b-"+suffix, "B goal"),
			}
		} else {
			offers = []map[string]any{
				fakeFeedOffer(idA, "Renamed offer", "goal-a-"+suffix, "Renamed goal"),
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"offers": offers, "total": len(offers)})
	}))
	t.Cleanup(feed.Close)

	client := pubscale.NewClient("app", "key").WithEndpoint(feed.URL)
	syncer := NewSyncService(db, client)

	round.Store(1)
	if _, err := syncer.Sync(ctx); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	round.Store(2)
	result, err := syncer.Sync(ctx)
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if result.Fetched != 1 {
		t.Fatalf("second sync fetched %d offers, want 1", result.Fetched)
	}

	var rows, goalRows int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM offers WHERE pubscale_offer_id = ANY($1)`, []string{idA, idB}).Scan(&rows); err != nil || rows != 2 {
		t.Fatalf("offer rows = %d (err %v), want 2 (no duplicates)", rows, err)
	}
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM offer_goals WHERE offer_id IN (SELECT id FROM offers WHERE pubscale_offer_id = $1)`, idA).Scan(&goalRows); err != nil || goalRows != 1 {
		t.Fatalf("goal rows for A = %d (err %v), want 1 (no duplicates)", goalRows, err)
	}

	var name, goalTitle string
	var activeA, activeB bool
	if err := db.QueryRow(ctx, `SELECT name, is_active FROM offers WHERE pubscale_offer_id = $1`, idA).Scan(&name, &activeA); err != nil {
		t.Fatalf("read A: %v", err)
	}
	if err := db.QueryRow(ctx, `SELECT is_active FROM offers WHERE pubscale_offer_id = $1`, idB).Scan(&activeB); err != nil {
		t.Fatalf("read B: %v", err)
	}
	if err := db.QueryRow(ctx, `SELECT title FROM offer_goals WHERE offer_id IN (SELECT id FROM offers WHERE pubscale_offer_id = $1)`, idA).Scan(&goalTitle); err != nil {
		t.Fatalf("read goal: %v", err)
	}
	if name != "Renamed offer" || goalTitle != "Renamed goal" || !activeA {
		t.Fatalf("A not updated: name=%q goal=%q active=%v", name, goalTitle, activeA)
	}
	if activeB {
		t.Fatalf("offer B left the feed and must be deactivated")
	}
}
