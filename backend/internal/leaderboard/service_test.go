package leaderboard

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/auth"
	"github.com/redis/go-redis/v9"
)

func TestPeriodKeysUseUTCAndSundayWeekStart(t *testing.T) {
	saturday := time.Date(2026, 12, 5, 23, 59, 0, 0, time.UTC)
	sunday := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	if got := periodKey(PeriodDaily, saturday); got != "lb:daily:2026-12-05" {
		t.Fatalf("Saturday daily key = %q", got)
	}
	if got := periodKey(PeriodDaily, sunday); got != "lb:daily:2026-12-06" {
		t.Fatalf("Sunday daily key = %q", got)
	}
	if got := periodKey(PeriodWeekly, saturday); got != "lb:weekly:2026-11-29" {
		t.Fatalf("Saturday weekly key = %q", got)
	}
	if got := periodKey(PeriodWeekly, sunday); got != "lb:weekly:2026-12-06" {
		t.Fatalf("Sunday weekly key = %q", got)
	}
	if got := resetTime(PeriodDaily, saturday); !got.Equal(sunday) {
		t.Fatalf("daily reset = %s, want %s", got, sunday)
	}
	if got := resetTime(PeriodWeekly, saturday); !got.Equal(time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("weekly reset = %s", got)
	}
}

func TestWeekStartForSundayIsSameDay(t *testing.T) {
	sunday := time.Date(2026, 12, 6, 15, 30, 0, 0, time.UTC)
	if got := weekStart(sunday); !got.Equal(time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("weekStart(Sunday) = %s", got)
	}
}

func redisTestClient(t *testing.T) *redis.Client {
	t.Helper()
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		url = "redis://localhost:6379/0"
	}
	options, err := redis.ParseURL(url)
	if err != nil {
		t.Fatalf("parse Redis URL: %v", err)
	}
	client := redis.NewClient(options)
	if err := client.Ping(context.Background()).Err(); err != nil {
		t.Skipf("Redis integration test skipped: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestUpdateCreditWritesThreeSortedSetsAndGetReturnsTop50(t *testing.T) {
	client := redisTestClient(t)
	service := NewService(nil, client)
	userID := fmt.Sprintf("leaderboard-test-%d", time.Now().UnixNano())
	now := time.Now().UTC()
	keys := []string{periodKey(PeriodDaily, now), periodKey(PeriodWeekly, now), periodKey(PeriodAllTime, now)}
	t.Cleanup(func() {
		for _, key := range keys {
			_ = client.ZRem(context.Background(), key, userID).Err()
		}
		_ = client.Del(context.Background(), profileKey(userID)).Err()
	})
	if err := service.CacheProfile(context.Background(), auth.User{ID: userID, Name: "Leaderboard Test", AvatarURL: "avatar"}); err != nil {
		t.Fatalf("cache profile: %v", err)
	}
	if err := service.UpdateCredit(context.Background(), userID, "12.5"); err != nil {
		t.Fatalf("update credit: %v", err)
	}
	for _, key := range keys {
		score, err := client.ZScore(context.Background(), key, userID).Result()
		if err != nil || score != 12.5 {
			t.Fatalf("score in %s = %v, %v; want 12.5", key, score, err)
		}
	}
	result, err := service.Get(context.Background(), userID, PeriodAllTime)
	if err != nil {
		t.Fatalf("get leaderboard: %v", err)
	}
	found := false
	for _, entry := range result.Entries {
		if entry.UserID == userID {
			found = true
			if entry.Coins != 12.5 || !entry.IsCurrentUser {
				t.Fatalf("current leaderboard entry = %+v", entry)
			}
		}
	}
	if !found || result.MyRank < 1 || result.MyCoins != 12.5 {
		t.Fatalf("leaderboard result = %+v", result)
	}
}

func TestValidPeriod(t *testing.T) {
	for _, period := range []Period{PeriodDaily, PeriodWeekly, PeriodAllTime} {
		if !validPeriod(period) {
			t.Errorf("%q should be valid", period)
		}
	}
	if validPeriod("monthly") {
		t.Error("monthly should be invalid")
	}
}
