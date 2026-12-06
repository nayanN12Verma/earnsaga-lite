package offers

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/auth"
)

type ListService struct {
	db *pgxpool.Pool
}

type OfferSummary struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	IconURL     string  `json:"icon_url"`
	OfferType   string  `json:"offer_type"`
	OS          string  `json:"os"`
	PayoutCoins float64 `json:"payout_coins"`
	GoalCount   int     `json:"goal_count"`
	IsSandbox   bool    `json:"is_sandbox"`
	Status      *string `json:"status,omitempty"`
}

type ListResponse struct {
	Offers []OfferSummary `json:"offers"`
	Total  int            `json:"total"`
	Page   int            `json:"page"`
	Limit  int            `json:"limit"`
}

func NewListService(db *pgxpool.Pool) *ListService {
	return &ListService{db: db}
}

func (s *ListService) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
			return
		}

		search := strings.TrimSpace(r.URL.Query().Get("search"))
		if len(search) > 100 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "search is too long"})
			return
		}
		platform := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("platform")))
		if platform == "all" {
			platform = ""
		}
		if platform != "" && platform != "android" && platform != "ios" && platform != "web" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "platform must be android, ios, web, or all"})
			return
		}

		page, limit, err := pagination(r)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}

		response, err := s.List(r.Context(), userID, search, platform, page, limit)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "unable to load offers"})
			return
		}
		writeJSON(w, http.StatusOK, response)
	})
}

func (s *ListService) List(
	ctx context.Context,
	userID string,
	search string,
	platform string,
	page int,
	limit int,
) (ListResponse, error) {
	var total int
	if err := s.db.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM offers
		WHERE is_active = TRUE
		  AND ($1 = '' OR name ILIKE '%' || $1 || '%')
		  AND ($2 = '' OR os = $2)
	`, search, platform).Scan(&total); err != nil {
		return ListResponse{}, err
	}

	offset := (page - 1) * limit
	rows, err := s.db.Query(ctx, `
		SELECT
			o.id,
			o.name,
			o.description,
			o.icon_url,
			o.offer_type,
			o.os,
			o.payout_coins,
			COUNT(DISTINCT g.id)::int AS goal_count,
			o.is_sandbox,
			uo.status
		FROM offers o
		LEFT JOIN offer_goals g
			ON g.offer_id = o.id AND g.is_active = TRUE
		LEFT JOIN user_offers uo
			ON uo.offer_id = o.id AND uo.user_id = $1
		WHERE o.is_active = TRUE
		  AND ($2 = '' OR o.name ILIKE '%' || $2 || '%')
		  AND ($3 = '' OR o.os = $3)
		GROUP BY o.id, uo.status
		ORDER BY o.is_sandbox DESC, o.payout_coins DESC, o.updated_at DESC, o.id DESC
		LIMIT $4 OFFSET $5
	`, userID, search, platform, limit, offset)
	if err != nil {
		return ListResponse{}, err
	}
	defer rows.Close()

	result := ListResponse{
		Offers: make([]OfferSummary, 0),
		Total:  total,
		Page:   page,
		Limit:  limit,
	}
	for rows.Next() {
		var offer OfferSummary
		if err := rows.Scan(
			&offer.ID,
			&offer.Name,
			&offer.Description,
			&offer.IconURL,
			&offer.OfferType,
			&offer.OS,
			&offer.PayoutCoins,
			&offer.GoalCount,
			&offer.IsSandbox,
			&offer.Status,
		); err != nil {
			return ListResponse{}, err
		}
		result.Offers = append(result.Offers, offer)
	}
	if err := rows.Err(); err != nil {
		return ListResponse{}, err
	}
	return result, nil
}

func pagination(r *http.Request) (int, int, error) {
	page := 1
	limit := 12
	var err error
	if value := r.URL.Query().Get("page"); value != "" {
		page, err = strconv.Atoi(value)
		if err != nil || page < 1 {
			return 0, 0, strconv.ErrSyntax
		}
	}
	if value := r.URL.Query().Get("limit"); value != "" {
		limit, err = strconv.Atoi(value)
		if err != nil || limit < 1 || limit > 50 {
			return 0, 0, strconv.ErrRange
		}
	}
	return page, limit, nil
}
