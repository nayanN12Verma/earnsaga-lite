package leaderboard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/auth"
	"github.com/redis/go-redis/v9"
)

const updateChannel = "leaderboard:updates"

type Period string

const (
	PeriodDaily   Period = "daily"
	PeriodWeekly  Period = "weekly"
	PeriodAllTime Period = "alltime"
)

type Service struct {
	db    *pgxpool.Pool
	redis *redis.Client
}

type Entry struct {
	Rank          int     `json:"rank"`
	UserID        string  `json:"user_id"`
	Name          string  `json:"name"`
	Avatar        string  `json:"avatar_url"`
	Coins         float64 `json:"coins"`
	IsCurrentUser bool    `json:"is_current_user"`
}

type Response struct {
	Period   Period  `json:"period"`
	Entries  []Entry `json:"entries"`
	MyRank   int     `json:"my_rank"`
	MyCoins  float64 `json:"my_coins"`
	ResetsAt string  `json:"resets_at"`
}

func NewService(db *pgxpool.Pool, cache *redis.Client) *Service {
	return &Service{db: db, redis: cache}
}

func (s *Service) CacheProfile(ctx context.Context, user auth.User) error {
	return s.redis.HSet(ctx, profileKey(user.ID), map[string]any{
		"name":       user.Name,
		"avatar_url": user.AvatarURL,
	}).Err()
}

func (s *Service) UpdateCredit(ctx context.Context, userID, amount string) error {
	increment, err := strconv.ParseFloat(amount, 64)
	if err != nil || increment <= 0 {
		return fmt.Errorf("invalid leaderboard credit %q", amount)
	}
	now := time.Now().UTC()
	keys := []string{periodKey(PeriodDaily, now), periodKey(PeriodWeekly, now), periodKey(PeriodAllTime, now)}
	pipe := s.redis.Pipeline()
	for _, key := range keys {
		pipe.ZIncrBy(ctx, key, increment, userID)
	}
	pipe.Expire(ctx, keys[0], 48*time.Hour)
	pipe.Expire(ctx, keys[1], 8*24*time.Hour)
	pipe.Publish(ctx, updateChannel, userID)
	_, err = pipe.Exec(ctx)
	return err
}

func (s *Service) Get(ctx context.Context, userID string, period Period) (Response, error) {
	if !validPeriod(period) {
		return Response{}, errors.New("period must be daily, weekly, or alltime")
	}
	now := time.Now().UTC()
	key := periodKey(period, now)
	items, err := s.redis.ZRevRangeWithScores(ctx, key, 0, 49).Result()
	if err != nil {
		return Response{}, err
	}
	entries := make([]Entry, 0, len(items))
	for index, item := range items {
		member, ok := item.Member.(string)
		if !ok {
			continue
		}
		profile, err := s.redis.HGetAll(ctx, profileKey(member)).Result()
		if err != nil {
			return Response{}, err
		}
		entries = append(entries, Entry{
			Rank:          index + 1,
			UserID:        member,
			Name:          profile["name"],
			Avatar:        profile["avatar_url"],
			Coins:         item.Score,
			IsCurrentUser: member == userID,
		})
	}

	rank := 0
	coins := 0.0
	if userID != "" {
		if value, err := s.redis.ZRevRank(ctx, key, userID).Result(); err == nil {
			rank = int(value) + 1
			coins, _ = s.redis.ZScore(ctx, key, userID).Result()
		} else if !errors.Is(err, redis.Nil) {
			return Response{}, err
		}
	}
	resetsAt := ""
	if period != PeriodAllTime {
		resetsAt = resetTime(period, now).Format(time.RFC3339)
	}
	return Response{
		Period:   period,
		Entries:  entries,
		MyRank:   rank,
		MyCoins:  coins,
		ResetsAt: resetsAt,
	}, nil
}

func (s *Service) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
			return
		}
		period := Period(strings.ToLower(strings.TrimSpace(r.URL.Query().Get("period"))))
		if period == "" {
			period = PeriodDaily
		}
		result, err := s.Get(r.Context(), userID, period)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
}

func (s *Service) StreamHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
			return
		}
		period := Period(strings.ToLower(strings.TrimSpace(r.URL.Query().Get("period"))))
		if period == "" {
			period = PeriodDaily
		}
		if !validPeriod(period) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "period must be daily, weekly, or alltime"})
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		// The server has a short WriteTimeout for normal requests; a live stream
		// must outlive it, so remove the write deadline for this connection only.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")

		send := func(event string, value any) error {
			data, err := json.Marshal(value)
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data); err != nil {
				return err
			}
			flusher.Flush()
			return nil
		}
		initial, err := s.Get(r.Context(), userID, period)
		if err != nil {
			return
		}
		if err := send("leaderboard", initial); err != nil {
			return
		}

		pubsub := s.redis.Subscribe(r.Context(), updateChannel)
		defer pubsub.Close()
		heartbeat := time.NewTicker(20 * time.Second)
		defer heartbeat.Stop()
		var lastSent time.Time
		for {
			select {
			case <-r.Context().Done():
				return
			case <-heartbeat.C:
				if err := send("heartbeat", map[string]string{"time": time.Now().UTC().Format(time.RFC3339)}); err != nil {
					return
				}
			case message := <-pubsub.Channel():
				if time.Since(lastSent) < time.Second {
					continue
				}
				current, err := s.Get(r.Context(), userID, period)
				if err != nil {
					continue
				}
				if err := send("leaderboard", current); err != nil {
					return
				}
				lastSent = time.Now()
				_ = message
			}
		}
	})
}

// RebuildIfEmpty hydrates Redis from credits after a restart when the
// all-time leaderboard key does not exist yet.
func (s *Service) RebuildIfEmpty(ctx context.Context) error {
	exists, err := s.redis.Exists(ctx, periodKey(PeriodAllTime, time.Now().UTC())).Result()
	if err != nil || exists > 0 {
		return err
	}
	rows, err := s.db.Query(ctx, `
		SELECT t.user_id::text, u.name, u.avatar_url, t.amount, t.created_at
		FROM transactions t
		JOIN users u ON u.id = t.user_id
		WHERE t.transaction_type = 'credit'
		ORDER BY t.created_at
	`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var userID, name, avatar string
		var amount float64
		var createdAt time.Time
		if err := rows.Scan(&userID, &name, &avatar, &amount, &createdAt); err != nil {
			return err
		}
		if err := s.cacheRebuildEntry(ctx, userID, name, avatar, amount, createdAt); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (s *Service) cacheRebuildEntry(ctx context.Context, userID, name, avatar string, amount float64, createdAt time.Time) error {
	now := time.Now().UTC()
	pipe := s.redis.Pipeline()
	pipe.HSet(ctx, profileKey(userID), map[string]any{"name": name, "avatar_url": avatar})
	pipe.ZIncrBy(ctx, periodKey(PeriodAllTime, now), amount, userID)
	if sameUTCDate(createdAt, now) {
		pipe.ZIncrBy(ctx, periodKey(PeriodDaily, now), amount, userID)
	}
	if periodKey(PeriodWeekly, createdAt) == periodKey(PeriodWeekly, now) {
		pipe.ZIncrBy(ctx, periodKey(PeriodWeekly, now), amount, userID)
	}
	_, err := pipe.Exec(ctx)
	return err
}

func periodKey(period Period, now time.Time) string {
	now = now.UTC()
	switch period {
	case PeriodDaily:
		return "lb:daily:" + now.Format("2006-01-02")
	case PeriodWeekly:
		return "lb:weekly:" + weekStart(now).Format("2006-01-02")
	default:
		return "lb:alltime"
	}
}

func weekStart(value time.Time) time.Time {
	value = value.UTC()
	daysSinceSunday := int(value.Weekday())
	return time.Date(value.Year(), value.Month(), value.Day()-daysSinceSunday, 0, 0, 0, 0, time.UTC)
}

func resetTime(period Period, now time.Time) time.Time {
	now = now.UTC()
	switch period {
	case PeriodDaily:
		return time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC)
	case PeriodWeekly:
		start := weekStart(now)
		return start.AddDate(0, 0, 7)
	default:
		return time.Time{}
	}
}

func validPeriod(period Period) bool {
	return period == PeriodDaily || period == PeriodWeekly || period == PeriodAllTime
}

func sameUTCDate(left, right time.Time) bool {
	return left.UTC().Format("2006-01-02") == right.UTC().Format("2006-01-02")
}

func profileKey(userID string) string {
	return "leaderboard:user:" + userID
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
