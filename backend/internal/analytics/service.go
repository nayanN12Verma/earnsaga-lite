package analytics

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/auth"
)

const (
	minEventTime = 24 * time.Hour
	maxFuture    = 5 * time.Minute
)

type Service struct {
	db *pgxpool.Pool
}

type EventRequest struct {
	EventType string `json:"event_type"`
	OfferID   *int64 `json:"offer_id"`
	UserID    string `json:"user_id"`
	Timestamp string `json:"timestamp"`
}

type AnalyticsRow struct {
	Date        string  `json:"date,omitempty"`
	OfferID     *int64  `json:"offer_id,omitempty"`
	OfferName   string  `json:"offer_name,omitempty"`
	Impressions int64   `json:"impressions"`
	Clicks      int64   `json:"clicks"`
	Revenue     float64 `json:"revenue"`
	DAU         int64   `json:"dau"`
}

type Totals struct {
	Impressions int64   `json:"impressions"`
	Clicks      int64   `json:"clicks"`
	Revenue     float64 `json:"revenue"`
	DAU         int64   `json:"dau"`
}

type AnalyticsResponse struct {
	From    string         `json:"from"`
	To      string         `json:"to"`
	GroupBy string         `json:"group_by"`
	Rows    []AnalyticsRow `json:"rows"`
	Totals  Totals         `json:"totals"`
}

func NewService(db *pgxpool.Pool) *Service {
	return &Service{db: db}
}

func (s *Service) EventHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
			return
		}
		var request EventRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
			return
		}
		if request.UserID != userID {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "event user does not match session"})
			return
		}
		occurredAt, err := validateEvent(request)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if _, err := s.db.Exec(r.Context(), `
			INSERT INTO events (event_type, offer_id, user_id, occurred_at)
			VALUES ($1, $2, $3, $4)
		`, request.EventType, request.OfferID, userID, occurredAt); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unable to save event"})
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "accepted"})
	})
}

func (s *Service) AnalyticsHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		from, to, groupBy, offerIDs, err := parseFilters(r)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		result, err := s.Aggregate(r.Context(), from, to, groupBy, offerIDs)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "unable to load analytics"})
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
}

func validateEvent(request EventRequest) (time.Time, error) {
	if request.EventType != "impression" && request.EventType != "click" && request.EventType != "page_view" {
		return time.Time{}, errors.New("event_type must be impression, click, or page_view")
	}
	if (request.EventType == "impression" || request.EventType == "click") &&
		(request.OfferID == nil || *request.OfferID < 1) {
		return time.Time{}, errors.New("offer_id is required for impressions and clicks")
	}
	occurredAt, err := time.Parse(time.RFC3339Nano, request.Timestamp)
	if err != nil {
		return time.Time{}, errors.New("timestamp must be RFC3339")
	}
	now := time.Now()
	if occurredAt.Before(now.Add(-minEventTime)) || occurredAt.After(now.Add(maxFuture)) {
		return time.Time{}, errors.New("timestamp is outside the allowed time window")
	}
	return occurredAt.UTC(), nil
}

func parseFilters(r *http.Request) (time.Time, time.Time, string, []int64, error) {
	now := time.Now().UTC()
	fromText := r.URL.Query().Get("from")
	toText := r.URL.Query().Get("to")
	if fromText == "" {
		fromText = now.AddDate(0, 0, -6).Format("2006-01-02")
	}
	if toText == "" {
		toText = now.Format("2006-01-02")
	}
	fromDate, err := time.Parse("2006-01-02", fromText)
	if err != nil {
		return time.Time{}, time.Time{}, "", nil, errors.New("from must be YYYY-MM-DD")
	}
	toDate, err := time.Parse("2006-01-02", toText)
	if err != nil || toDate.Before(fromDate) {
		return time.Time{}, time.Time{}, "", nil, errors.New("to must be YYYY-MM-DD and not before from")
	}
	groupBy := r.URL.Query().Get("group_by")
	if groupBy == "" {
		groupBy = "date,offer"
	}
	if groupBy != "date" && groupBy != "offer" && groupBy != "date,offer" {
		return time.Time{}, time.Time{}, "", nil, errors.New("group_by must be date, offer, or date,offer")
	}
	var offerIDs []int64
	for _, value := range strings.Split(r.URL.Query().Get("offer_ids"), ",") {
		if strings.TrimSpace(value) == "" {
			continue
		}
		id, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil || id < 1 {
			return time.Time{}, time.Time{}, "", nil, errors.New("offer_ids must be comma-separated positive integers")
		}
		offerIDs = append(offerIDs, id)
	}
	return fromDate.UTC(), toDate.UTC().AddDate(0, 0, 1), groupBy, offerIDs, nil
}

func (s *Service) Aggregate(ctx context.Context, from, to time.Time, groupBy string, offerIDs []int64) (AnalyticsResponse, error) {
	filter := ""
	args := []any{from, to}
	if len(offerIDs) > 0 {
		filter = " AND offer_id = ANY($3::bigint[])"
		args = append(args, offerIDs)
	}
	eventsQuery := `
		SELECT (e.occurred_at AT TIME ZONE 'UTC')::date, e.offer_id,
			COALESCE(o.name, ''), e.event_type, COUNT(*)
		FROM events e
		LEFT JOIN offers o ON o.id = e.offer_id
		WHERE e.occurred_at >= $1 AND e.occurred_at < $2` + filter + `
		GROUP BY 1, 2, 3, 4`
	rows, err := s.db.Query(ctx, eventsQuery, args...)
	if err != nil {
		return AnalyticsResponse{}, err
	}
	defer rows.Close()

	type key struct {
		date     string
		offerID  int64
		hasOffer bool
	}
	resultRows := make(map[key]*AnalyticsRow)
	total := Totals{}
	for rows.Next() {
		var date time.Time
		var offerID *int64
		var name string
		var eventType string
		var count int64
		if err := rows.Scan(&date, &offerID, &name, &eventType, &count); err != nil {
			return AnalyticsResponse{}, err
		}
		rowKey := analyticsKey(groupBy, date, offerID)
		row := resultRows[rowKey]
		if row == nil {
			rowName := ""
			if rowKey.hasOffer {
				rowName = name
			}
			row = &AnalyticsRow{Date: rowKey.date, OfferID: nullableID(rowKey), OfferName: rowName}
			resultRows[rowKey] = row
		} else if rowKey.hasOffer && row.OfferName == "" {
			row.OfferName = name
		}
		if eventType == "impression" {
			row.Impressions += count
			total.Impressions += count
		} else if eventType == "click" {
			row.Clicks += count
			total.Clicks += count
		}
	}
	if err := rows.Err(); err != nil {
		return AnalyticsResponse{}, err
	}

	revenueQuery := `
		SELECT (t.created_at AT TIME ZONE 'UTC')::date, t.offer_id,
			COALESCE(o.name, ''), COALESCE(SUM(t.amount), 0)
		FROM transactions t
		LEFT JOIN offers o ON o.id = t.offer_id
		WHERE t.transaction_type = 'credit' AND t.created_at >= $1 AND t.created_at < $2` + filter + `
		GROUP BY 1, 2, 3`
	revenueRows, err := s.db.Query(ctx, revenueQuery, args...)
	if err != nil {
		return AnalyticsResponse{}, err
	}
	defer revenueRows.Close()
	for revenueRows.Next() {
		var date time.Time
		var offerID *int64
		var name string
		var revenue float64
		if err := revenueRows.Scan(&date, &offerID, &name, &revenue); err != nil {
			return AnalyticsResponse{}, err
		}
		rowKey := analyticsKey(groupBy, date, offerID)
		row := resultRows[rowKey]
		if row == nil {
			rowName := ""
			if rowKey.hasOffer {
				rowName = name
			}
			row = &AnalyticsRow{Date: rowKey.date, OfferID: nullableID(rowKey), OfferName: rowName}
			resultRows[rowKey] = row
		}
		row.Revenue += revenue
		total.Revenue += revenue
	}
	if err := revenueRows.Err(); err != nil {
		return AnalyticsResponse{}, err
	}

	dauRows, err := s.db.Query(ctx, `
		SELECT (occurred_at AT TIME ZONE 'UTC')::date, offer_id, COUNT(DISTINCT user_id)
		FROM events
		WHERE occurred_at >= $1 AND occurred_at < $2`+filter+`
		GROUP BY 1, 2
	`, args...)
	if err != nil {
		return AnalyticsResponse{}, err
	}
	defer dauRows.Close()
	for dauRows.Next() {
		var date time.Time
		var offerID *int64
		var dau int64
		if err := dauRows.Scan(&date, &offerID, &dau); err != nil {
			return AnalyticsResponse{}, err
		}
		rowKey := analyticsKey(groupBy, date, offerID)
		row := resultRows[rowKey]
		if row == nil {
			row = &AnalyticsRow{Date: rowKey.date, OfferID: nullableID(rowKey)}
			resultRows[rowKey] = row
		}
		row.DAU = dau
	}
	if err := dauRows.Err(); err != nil {
		return AnalyticsResponse{}, err
	}

	// DAU in totals is distinct across the selected range, not the sum of
	// per-offer rows.
	dauQuery := `SELECT COUNT(DISTINCT user_id) FROM events WHERE occurred_at >= $1 AND occurred_at < $2` + filter
	if err := s.db.QueryRow(ctx, dauQuery, args...).Scan(&total.DAU); err != nil {
		return AnalyticsResponse{}, err
	}
	result := AnalyticsResponse{From: from.Format("2006-01-02"), To: to.AddDate(0, 0, -1).Format("2006-01-02"), GroupBy: groupBy, Totals: total}
	for _, row := range resultRows {
		result.Rows = append(result.Rows, *row)
	}
	sortRows(result.Rows, groupBy)
	return result, nil
}

func analyticsKey(groupBy string, date time.Time, offerID *int64) struct {
	date     string
	offerID  int64
	hasOffer bool
} {
	key := struct {
		date     string
		offerID  int64
		hasOffer bool
	}{}
	if groupBy == "date" || groupBy == "date,offer" {
		key.date = date.UTC().Format("2006-01-02")
	}
	if (groupBy == "offer" || groupBy == "date,offer") && offerID != nil {
		key.offerID = *offerID
		key.hasOffer = true
	}
	return key
}

func nullableID(key struct {
	date     string
	offerID  int64
	hasOffer bool
}) *int64 {
	if !key.hasOffer {
		return nil
	}
	value := key.offerID
	return &value
}

func sortRows(rows []AnalyticsRow, groupBy string) {
	for i := 1; i < len(rows); i++ {
		for j := i; j > 0 && rowBefore(rows[j], rows[j-1], groupBy); j-- {
			rows[j], rows[j-1] = rows[j-1], rows[j]
		}
	}
}

func rowBefore(left, right AnalyticsRow, groupBy string) bool {
	if groupBy == "offer" {
		return idValue(left.OfferID) < idValue(right.OfferID)
	}
	if left.Date != right.Date {
		return left.Date < right.Date
	}
	return idValue(left.OfferID) < idValue(right.OfferID)
}

func idValue(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
