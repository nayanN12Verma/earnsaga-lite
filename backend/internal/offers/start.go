package offers

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/auth"
)

var ErrOfferUnavailable = errors.New("offer is not available")

type StartService struct {
	db *pgxpool.Pool
}

type StartResult struct {
	OfferID        int64     `json:"offer_id"`
	Status         string    `json:"status"` // in_progress | completed
	TrackingURL    string    `json:"tracking_url"`
	StartedAt      time.Time `json:"started_at"`
	AlreadyStarted bool      `json:"already_started"`
}

func NewStartService(db *pgxpool.Pool) *StartService {
	return &StartService{db: db}
}

func (s *StartService) Handler() http.Handler {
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

		result, err := s.Start(r.Context(), userID, offerID)
		switch {
		case errors.Is(err, ErrOfferNotFound):
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "offer not found"})
		case errors.Is(err, ErrOfferUnavailable):
			writeJSON(w, http.StatusConflict, map[string]string{"error": "this offer is no longer available"})
		case err != nil:
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "unable to start offer"})
		default:
			// A repeat start is not an error: we return the saved state with 200.
			writeJSON(w, http.StatusOK, result)
		}
	})
}

// Start records that the user started the offer. It is idempotent: the
// UNIQUE (user_id, offer_id) constraint guarantees one row, even when two
// requests race, and a repeat call simply returns the saved state.
func (s *StartService) Start(ctx context.Context, userID string, offerID int64) (StartResult, error) {
	if existing, found, err := s.existing(ctx, userID, offerID); err != nil {
		return StartResult{}, err
	} else if found {
		return existing, nil
	}

	var template string
	var active bool
	err := s.db.QueryRow(ctx, `
		SELECT tracking_url, is_active FROM offers WHERE id = $1
	`, offerID).Scan(&template, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return StartResult{}, ErrOfferNotFound
	}
	if err != nil {
		return StartResult{}, err
	}
	if !active || strings.TrimSpace(template) == "" {
		return StartResult{}, ErrOfferUnavailable
	}

	trackingURL := BuildTrackingURL(template, userID)
	result := StartResult{OfferID: offerID}
	err = s.db.QueryRow(ctx, `
		INSERT INTO user_offers (user_id, offer_id, status, tracking_url)
		VALUES ($1, $2, 'in_progress', $3)
		ON CONFLICT (user_id, offer_id) DO NOTHING
		RETURNING status, tracking_url, started_at
	`, userID, offerID, trackingURL).Scan(&result.Status, &result.TrackingURL, &result.StartedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		// Another request inserted the row first; return that one.
		existing, found, lookupErr := s.existing(ctx, userID, offerID)
		if lookupErr != nil {
			return StartResult{}, lookupErr
		}
		if !found {
			return StartResult{}, errors.New("user offer disappeared after conflict")
		}
		return existing, nil
	}
	if err != nil {
		return StartResult{}, err
	}
	return result, nil
}

func (s *StartService) existing(ctx context.Context, userID string, offerID int64) (StartResult, bool, error) {
	result := StartResult{OfferID: offerID, AlreadyStarted: true}
	err := s.db.QueryRow(ctx, `
		SELECT status, tracking_url, started_at
		FROM user_offers
		WHERE user_id = $1 AND offer_id = $2
	`, userID, offerID).Scan(&result.Status, &result.TrackingURL, &result.StartedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return StartResult{}, false, nil
	}
	if err != nil {
		return StartResult{}, false, err
	}
	return result, true, nil
}

// BuildTrackingURL fills PubScale's placeholders. {your_user_id} becomes our
// user ID, which PubScale sends back in the S2S callback. This is a web app, so
// there is no advertising ID: {gaid_for_android} and {idfa_for_ios} become empty.
func BuildTrackingURL(template, userID string) string {
	return strings.NewReplacer(
		"{your_user_id}", url.QueryEscape(userID),
		"{gaid_for_android}", "",
		"{idfa_for_ios}", "",
	).Replace(template)
}
