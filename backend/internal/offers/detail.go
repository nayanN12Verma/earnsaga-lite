package offers

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/auth"
)

var ErrOfferNotFound = errors.New("offer not found")

type DetailService struct {
	db *pgxpool.Pool
}

type GoalDetail struct {
	ID           int64   `json:"id"`
	Title        string  `json:"title"`
	Instructions string  `json:"instructions"`
	RewardCoins  float64 `json:"reward_coins"`
	Completed    bool    `json:"completed"`
}

type OfferDetail struct {
	ID          int64        `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	IconURL     string       `json:"icon_url"`
	OfferType   string       `json:"offer_type"`
	OS          string       `json:"os"`
	PayoutCoins float64      `json:"payout_coins"`
	IsSandbox   bool         `json:"is_sandbox"`
	Status      string       `json:"status"` // not_started | in_progress | completed
	Goals       []GoalDetail `json:"goals"`
}

func NewDetailService(db *pgxpool.Pool) *DetailService {
	return &DetailService{db: db}
}

func (s *DetailService) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
			return
		}

		offerID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || offerID < 1 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid offer id"})
			return
		}

		detail, err := s.Get(r.Context(), userID, offerID)
		if errors.Is(err, ErrOfferNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "offer not found"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "unable to load offer"})
			return
		}
		writeJSON(w, http.StatusOK, detail)
	})
}

// Get returns an offer with its goals. An inactive offer is still visible to a
// user who already started it, so their progress never disappears.
func (s *DetailService) Get(ctx context.Context, userID string, offerID int64) (OfferDetail, error) {
	var detail OfferDetail
	var userStatus *string
	err := s.db.QueryRow(ctx, `
		SELECT o.id, o.name, o.description, o.icon_url, o.offer_type, o.os,
		       o.payout_coins, o.is_sandbox, uo.status
		FROM offers o
		LEFT JOIN user_offers uo ON uo.offer_id = o.id AND uo.user_id = $1
		WHERE o.id = $2 AND (o.is_active = TRUE OR uo.id IS NOT NULL)
	`, userID, offerID).Scan(
		&detail.ID, &detail.Name, &detail.Description, &detail.IconURL,
		&detail.OfferType, &detail.OS, &detail.PayoutCoins, &detail.IsSandbox, &userStatus,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return OfferDetail{}, ErrOfferNotFound
	}
	if err != nil {
		return OfferDetail{}, err
	}

	detail.Status = "not_started"
	if userStatus != nil {
		detail.Status = *userStatus
	}

	rows, err := s.db.Query(ctx, `
		SELECT g.id, g.title, g.instructions, g.reward_coins,
		       (p.goal_id IS NOT NULL) AS completed
		FROM offer_goals g
		LEFT JOIN user_goal_progress p ON p.goal_id = g.id AND p.user_id = $1
		WHERE g.offer_id = $2 AND g.is_active = TRUE
		ORDER BY g.display_order, g.id
	`, userID, offerID)
	if err != nil {
		return OfferDetail{}, err
	}
	defer rows.Close()

	detail.Goals = make([]GoalDetail, 0)
	for rows.Next() {
		var goal GoalDetail
		if err := rows.Scan(&goal.ID, &goal.Title, &goal.Instructions, &goal.RewardCoins, &goal.Completed); err != nil {
			return OfferDetail{}, err
		}
		goal.Instructions = CleanInstructions(goal.Instructions)
		detail.Goals = append(detail.Goals, goal)
	}
	return detail, rows.Err()
}

var (
	lineBreakTag = regexp.MustCompile(`(?i)<\s*br\s*/?\s*>`)
	blankLines   = regexp.MustCompile(`\n{3,}`)
)

// CleanInstructions turns PubScale's <br> tags into real new lines. Nothing else
// is interpreted as HTML: any other markup stays plain text and the frontend
// renders it as text, so it can never execute.
func CleanInstructions(raw string) string {
	text := lineBreakTag.ReplaceAllString(raw, "\n")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = blankLines.ReplaceAllString(text, "\n\n")
	return strings.TrimSpace(text)
}
