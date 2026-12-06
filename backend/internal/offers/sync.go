package offers

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/pubscale"
)

type SyncResult struct {
	Fetched     int `json:"fetched"`
	Upserted    int `json:"upserted"`
	Deactivated int `json:"deactivated"`
}

type SyncService struct {
	db             *pgxpool.Pool
	client         *pubscale.Client
	includeSandbox bool
}

func NewSyncService(db *pgxpool.Pool, client *pubscale.Client) *SyncService {
	return &SyncService{db: db, client: client}
}

// WithSandbox makes every sync also fetch PubScale's sandbox test offers.
func (s *SyncService) WithSandbox(enabled bool) *SyncService {
	s.includeSandbox = enabled
	return s
}

func (s *SyncService) Sync(ctx context.Context) (SyncResult, error) {
	offers, err := s.client.FetchAll(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	if s.includeSandbox {
		// Both feeds are merged before deactivation, so one feed never deactivates
		// the other one's offers. Any failure leaves the inventory unchanged.
		sandboxOffers, err := s.client.FetchSandbox(ctx)
		if err != nil {
			return SyncResult{}, err
		}
		offers = append(offers, sandboxOffers...)
	}
	if len(offers) == 0 {
		return SyncResult{}, fmt.Errorf("PubScale returned zero offers; existing inventory was left unchanged")
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return SyncResult{}, fmt.Errorf("begin offer sync transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	result := SyncResult{Fetched: len(offers)}
	activeIDs := make([]string, 0, len(offers))
	for _, offer := range offers {
		offerID, err := upsertOffer(ctx, tx, offer)
		if err != nil {
			return SyncResult{}, err
		}
		if err := syncGoals(ctx, tx, offerID, offer.Goals); err != nil {
			return SyncResult{}, err
		}
		activeIDs = append(activeIDs, offer.ID)
		result.Upserted++
	}

	var deactivated int
	err = tx.QueryRow(ctx, `
		WITH changed AS (
			UPDATE offers
			SET is_active = FALSE, updated_at = NOW()
			WHERE is_active = TRUE
			  AND NOT (pubscale_offer_id = ANY($1::text[]))
			RETURNING id
		)
		SELECT COUNT(*) FROM changed
	`, activeIDs).Scan(&deactivated)
	if err != nil {
		return SyncResult{}, fmt.Errorf("deactivate missing offers: %w", err)
	}
	result.Deactivated = deactivated

	if _, err := tx.Exec(ctx, `
		UPDATE offer_goals
		SET is_active = FALSE, updated_at = NOW()
		WHERE offer_id IN (SELECT id FROM offers WHERE is_active = FALSE)
	`); err != nil {
		return SyncResult{}, fmt.Errorf("deactivate goals for missing offers: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return SyncResult{}, fmt.Errorf("commit offer sync transaction: %w", err)
	}
	return result, nil
}

func upsertOffer(ctx context.Context, tx pgx.Tx, offer pubscale.Offer) (int64, error) {
	isActive := offerIsActive(offer)
	conversionLimit, conversionDuration := conversionCap(offer.ConversionCap)
	updatedAt := pubscale.UnixTime(offer.UpdatedUnix)

	var offerID int64
	err := tx.QueryRow(ctx, `
		INSERT INTO offers (
			pubscale_offer_id, name, description, icon_url, offer_type, package_id,
			landing_url, os, categories, geo_include, geo_exclude, payout_usd,
			payout_coins, coin_currency, tracking_url, tracking_url_base,
			conversion_cap_limit, conversion_cap_duration, pubscale_updated_at,
			raw, is_active, is_sandbox, last_synced_at, updated_at
		)
		VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14,
			$15, $16, $17, $18, $19, $20, $21, $22, NOW(), NOW()
		)
		ON CONFLICT (pubscale_offer_id) DO UPDATE SET
			name = EXCLUDED.name,
			description = EXCLUDED.description,
			icon_url = EXCLUDED.icon_url,
			offer_type = EXCLUDED.offer_type,
			package_id = EXCLUDED.package_id,
			landing_url = EXCLUDED.landing_url,
			os = EXCLUDED.os,
			categories = EXCLUDED.categories,
			geo_include = EXCLUDED.geo_include,
			geo_exclude = EXCLUDED.geo_exclude,
			payout_usd = EXCLUDED.payout_usd,
			payout_coins = EXCLUDED.payout_coins,
			coin_currency = EXCLUDED.coin_currency,
			tracking_url = EXCLUDED.tracking_url,
			tracking_url_base = EXCLUDED.tracking_url_base,
			conversion_cap_limit = EXCLUDED.conversion_cap_limit,
			conversion_cap_duration = EXCLUDED.conversion_cap_duration,
			pubscale_updated_at = EXCLUDED.pubscale_updated_at,
			raw = EXCLUDED.raw,
			is_active = EXCLUDED.is_active,
			is_sandbox = EXCLUDED.is_sandbox,
			last_synced_at = NOW(),
			updated_at = NOW()
		RETURNING id
	`,
		offer.ID,
		offer.Name,
		offer.Description.Raw,
		offer.Creatives.IconURL,
		offer.OfferType,
		offer.PackageID,
		offer.LandingURL,
		offer.OS,
		nonNilStrings(offer.Categories),
		nonNilStrings(offer.GeoTargeting.Include),
		nonNilStrings(offer.GeoTargeting.Exclude),
		offer.Payout.Amount,
		offer.InAppPayout.Amount,
		offer.InAppPayout.Currency,
		offer.TrackingURL,
		offer.TrackingBase,
		conversionLimit,
		conversionDuration,
		updatedAt,
		offer.RawJSON(),
		isActive,
		offer.Sandbox,
	).Scan(&offerID)
	if err != nil {
		return 0, fmt.Errorf("upsert offer %s: %w", offer.ID, err)
	}
	return offerID, nil
}

func syncGoals(ctx context.Context, tx pgx.Tx, offerID int64, goals []pubscale.Goal) error {
	if _, err := tx.Exec(ctx, `
		UPDATE offer_goals
		SET is_active = FALSE, updated_at = NOW()
		WHERE offer_id = $1
	`, offerID); err != nil {
		return fmt.Errorf("deactivate old goals for offer %d: %w", offerID, err)
	}

	for _, goal := range goals {
		if _, err := tx.Exec(ctx, `
			INSERT INTO offer_goals (
				offer_id, pubscale_goal_id, goal_value, title, instructions,
				reward_usd, reward_coins, display_order, is_active, updated_at
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, TRUE, NOW())
			ON CONFLICT (pubscale_goal_id) DO UPDATE SET
				offer_id = EXCLUDED.offer_id,
				goal_value = EXCLUDED.goal_value,
				title = EXCLUDED.title,
				instructions = EXCLUDED.instructions,
				reward_usd = EXCLUDED.reward_usd,
				reward_coins = EXCLUDED.reward_coins,
				display_order = EXCLUDED.display_order,
				is_active = TRUE,
				updated_at = NOW()
		`,
			offerID,
			goal.ID,
			goal.GoalValue,
			goal.Title,
			goal.Instructions,
			goal.Payout.Amount,
			goal.InAppPayout.Amount,
			goal.Order,
		); err != nil {
			return fmt.Errorf("upsert goal %s: %w", goal.ID, err)
		}
	}
	return nil
}

func offerIsActive(offer pubscale.Offer) bool {
	if offer.TrackingURL == "" || len(offer.Goals) == 0 {
		return false
	}
	return offer.ConversionCap == nil || offer.ConversionCap.Limit > 0
}

func conversionCap(cap *pubscale.Cap) (*int, *string) {
	if cap == nil {
		return nil, nil
	}
	return &cap.Limit, &cap.Duration
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
