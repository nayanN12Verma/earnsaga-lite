package offers

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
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
