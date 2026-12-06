package callbacks

import (
	"context"
	"crypto/md5"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/offers"
)

var (
	ErrInvalidValue     = errors.New("value must be a positive decimal")
	ErrInvalidSignature = errors.New("invalid signature")
	ErrMissingParameter = errors.New("missing required callback parameter")
	ErrIPNotAllowed     = errors.New("callback IP is not allowed")
)

var decimalValuePattern = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?$`)

type Service struct {
	db                 *pgxpool.Pool
	secret             string
	whitelistEnabled   bool
	allowedIPs         map[string]struct{}
	trustedProxyHeader bool
	onCredit           func(context.Context, string, string) error
}

type Config struct {
	Secret             string
	WhitelistEnabled   bool
	AllowedIPs         []string
	TrustedProxyHeader bool
}

type Result struct {
	Duplicate bool
	Amount    string
}

func NewService(db *pgxpool.Pool, cfg Config) *Service {
	allowed := make(map[string]struct{}, len(cfg.AllowedIPs))
	for _, value := range cfg.AllowedIPs {
		if ip := net.ParseIP(strings.TrimSpace(value)); ip != nil {
			allowed[ip.String()] = struct{}{}
		}
	}
	return &Service{
		db:                 db,
		secret:             cfg.Secret,
		whitelistEnabled:   cfg.WhitelistEnabled,
		allowedIPs:         allowed,
		trustedProxyHeader: cfg.TrustedProxyHeader,
	}
}

func (s *Service) WithCreditHook(hook func(context.Context, string, string) error) *Service {
	s.onCredit = hook
	return s
}

func (s *Service) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		params := r.URL.Query()
		sourceIP := s.sourceIP(r)
		result := "received"

		if s.whitelistEnabled && !s.ipAllowed(sourceIP) {
			result = "ip_not_allowed"
			s.log(r.Context(), params, sourceIP, result)
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "callback IP is not allowed"})
			return
		}

		userID := strings.TrimSpace(params.Get("user_id"))
		value := strings.TrimSpace(params.Get("value"))
		token := strings.TrimSpace(params.Get("token"))
		signature := strings.TrimSpace(params.Get("signature"))
		if userID == "" || value == "" || token == "" || signature == "" {
			result = "missing_parameter"
			s.log(r.Context(), params, sourceIP, result)
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "user_id, value, token, and signature are required"})
			return
		}

		amount, integerValue, err := normalizeValue(value)
		if err != nil {
			result = "invalid_value"
			s.log(r.Context(), params, sourceIP, result)
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if !verifySignature(s.secret, userID, integerValue, token, signature) {
			result = "invalid_signature"
			s.log(r.Context(), params, sourceIP, result)
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "invalid signature"})
			return
		}

		callbackResult, err := s.credit(r.Context(), callbackInput{
			UserID:    userID,
			Value:     amount,
			Token:     token,
			OfferRef:  strings.TrimSpace(params.Get("offer_id")),
			GoalValue: strings.TrimSpace(params.Get("goal_value")),
			GoalName:  strings.TrimSpace(params.Get("goal_name")),
		})
		if errors.Is(err, errUnknownUser) {
			result = "user_not_found"
			s.log(r.Context(), params, sourceIP, result)
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "user not found"})
			return
		}
		if err != nil {
			result = "credit_failed"
			s.log(r.Context(), params, sourceIP, result)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "unable to credit callback"})
			return
		}
		if !callbackResult.Duplicate && s.onCredit != nil {
			// The wallet transaction is already committed. A cache outage must
			// never make PubScale retry and risk a second wallet credit.
			_ = s.onCredit(r.Context(), userID, callbackResult.Amount)
		}
		if callbackResult.Duplicate {
			result = "duplicate"
		} else {
			result = "credited"
		}
		s.log(r.Context(), params, sourceIP, result)
		// 2xx is intentional for duplicates: it stops PubScale retrying a
		// callback that has already been safely applied.
		writeJSON(w, http.StatusOK, map[string]any{
			"status":    "ok",
			"duplicate": callbackResult.Duplicate,
		})
	})
}

type callbackInput struct {
	UserID    string
	Value     string
	Token     string
	OfferRef  string
	GoalValue string
	GoalName  string
}

var errUnknownUser = errors.New("callback user not found")

type offerInfo struct {
	ID          int64
	TrackingURL string
}

type goalInfo struct {
	ID      int64
	OfferID int64
	Title   string
}

func (s *Service) credit(ctx context.Context, input callbackInput) (Result, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("begin callback transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)`, input.UserID).Scan(&exists); err != nil {
		return Result{}, fmt.Errorf("check callback user: %w", err)
	}
	if !exists {
		return Result{}, errUnknownUser
	}

	offer, err := findOffer(ctx, tx, input.OfferRef)
	if err != nil {
		return Result{}, err
	}
	goal, err := findGoal(ctx, tx, offer, input.GoalValue, input.GoalName)
	if err != nil {
		return Result{}, err
	}

	var transactionID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO transactions (
			user_id, amount, transaction_type, source, offer_id, goal_id,
			callback_token, description
		)
		VALUES ($1, $2::numeric, 'credit', 'pubscale', $3, $4, $5, $6)
		ON CONFLICT (callback_token) DO NOTHING
		RETURNING id
	`, input.UserID, input.Value, nullableOfferID(offer), nullableGoalID(goal), input.Token, callbackDescription(offer, goal)).Scan(&transactionID)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := tx.Commit(ctx); err != nil {
			return Result{}, fmt.Errorf("commit duplicate callback: %w", err)
		}
		return Result{Duplicate: true, Amount: input.Value}, nil
	}
	if err != nil {
		return Result{}, fmt.Errorf("insert callback transaction: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO wallets (user_id, balance)
		VALUES ($1, 0)
		ON CONFLICT (user_id) DO NOTHING
	`, input.UserID); err != nil {
		return Result{}, fmt.Errorf("ensure wallet: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE wallets
		SET balance = balance + $2::numeric, updated_at = NOW()
		WHERE user_id = $1
	`, input.UserID, input.Value); err != nil {
		return Result{}, fmt.Errorf("credit wallet: %w", err)
	}

	if goal != nil {
		if _, err := tx.Exec(ctx, `
			INSERT INTO user_goal_progress (user_id, goal_id, transaction_id)
			VALUES ($1, $2, $3)
			ON CONFLICT (user_id, goal_id) DO UPDATE SET transaction_id = EXCLUDED.transaction_id
		`, input.UserID, goal.ID, transactionID); err != nil {
			return Result{}, fmt.Errorf("complete goal: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO user_offers (user_id, offer_id, status, tracking_url)
			VALUES ($1, $2, 'in_progress', $3)
			ON CONFLICT (user_id, offer_id) DO NOTHING
		`, input.UserID, goal.OfferID, offers.BuildTrackingURL(offer.TrackingURL, input.UserID)); err != nil {
			return Result{}, fmt.Errorf("create user offer: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE user_offers uo
			SET status = 'completed', completed_at = NOW()
			WHERE uo.user_id = $1
			  AND uo.offer_id = $2
			  AND EXISTS (SELECT 1 FROM offer_goals WHERE offer_id = uo.offer_id AND is_active = TRUE)
			  AND NOT EXISTS (
				SELECT 1
				FROM offer_goals g
				WHERE g.offer_id = uo.offer_id AND g.is_active = TRUE
				  AND NOT EXISTS (
					SELECT 1 FROM user_goal_progress p
					WHERE p.user_id = uo.user_id AND p.goal_id = g.id
				  )
			  )
		`, input.UserID, goal.OfferID); err != nil {
			return Result{}, fmt.Errorf("complete user offer: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return Result{}, fmt.Errorf("commit callback credit: %w", err)
	}
	return Result{Amount: input.Value}, nil
}

func findOffer(ctx context.Context, tx pgx.Tx, offerRef string) (*offerInfo, error) {
	if offerRef == "" {
		return nil, nil
	}
	var offer offerInfo
	err := tx.QueryRow(ctx, `
		SELECT id, tracking_url
		FROM offers
		WHERE pubscale_offer_id = $1 OR id::text = $1
		LIMIT 1
	`, offerRef).Scan(&offer.ID, &offer.TrackingURL)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find callback offer: %w", err)
	}
	return &offer, nil
}

func findGoal(ctx context.Context, tx pgx.Tx, offer *offerInfo, goalValue, goalName string) (*goalInfo, error) {
	if goalValue == "" && goalName == "" {
		return nil, nil
	}
	var goal goalInfo
	var err error
	if offer != nil {
		err = tx.QueryRow(ctx, `
			SELECT id, offer_id, title
			FROM offer_goals
			WHERE offer_id = $1 AND is_active = TRUE
			  AND ($2 = '' OR goal_value = $2)
			  AND ($3 = '' OR title = $3)
			ORDER BY id
			LIMIT 1
		`, offer.ID, goalValue, goalName).Scan(&goal.ID, &goal.OfferID, &goal.Title)
	} else {
		err = tx.QueryRow(ctx, `
			SELECT id, offer_id, title
			FROM offer_goals
			WHERE is_active = TRUE
			  AND (($1 <> '' AND goal_value = $1) OR ($2 <> '' AND title = $2))
			ORDER BY id
			LIMIT 1
		`, goalValue, goalName).Scan(&goal.ID, &goal.OfferID, &goal.Title)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find callback goal: %w", err)
	}
	return &goal, nil
}

func nullableOfferID(offer *offerInfo) any {
	if offer == nil {
		return nil
	}
	return offer.ID
}

func nullableGoalID(goal *goalInfo) any {
	if goal == nil {
		return nil
	}
	return goal.ID
}

func callbackDescription(offer *offerInfo, goal *goalInfo) string {
	if goal != nil {
		return "PubScale reward: " + goal.Title
	}
	if offer != nil {
		return "PubScale reward for offer"
	}
	return "PubScale reward"
}

func normalizeValue(value string) (amount string, integerValue string, err error) {
	value = strings.TrimSpace(value)
	if !decimalValuePattern.MatchString(value) {
		return "", "", ErrInvalidValue
	}
	parts := strings.SplitN(value, ".", 2)
	integerPart := strings.TrimLeft(parts[0], "0")
	if integerPart == "" {
		integerPart = "0"
	}
	fraction := ""
	if len(parts) == 2 {
		fraction = strings.TrimRight(parts[1], "0")
	}
	if fraction == "" {
		amount = integerPart
	} else {
		amount = integerPart + "." + fraction
	}
	if integerPart == "0" && fraction == "" {
		return "", "", ErrInvalidValue
	}
	if integerPart == "0" && strings.Trim(fraction, "0") == "" {
		return "", "", ErrInvalidValue
	}
	return amount, integerPart, nil
}

func Signature(secret, userID, integerValue, token string) string {
	sum := md5.Sum([]byte(secret + "." + userID + "." + integerValue + "." + token))
	return hex.EncodeToString(sum[:])
}

func verifySignature(secret, userID, integerValue, token, provided string) bool {
	expected := Signature(secret, userID, integerValue, token)
	actual := strings.ToLower(strings.TrimSpace(provided))
	return subtle.ConstantTimeCompare([]byte(expected), []byte(actual)) == 1
}

func (s *Service) sourceIP(r *http.Request) string {
	if s.trustedProxyHeader {
		if forwarded := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0]); net.ParseIP(forwarded) != nil {
			return forwarded
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func (s *Service) ipAllowed(ip string) bool {
	_, ok := s.allowedIPs[net.ParseIP(ip).String()]
	return ok
}

func (s *Service) log(ctx context.Context, params url.Values, sourceIP, result string) {
	raw, err := json.Marshal(params)
	if err != nil {
		return
	}
	_, _ = s.db.Exec(ctx, `
		INSERT INTO s2s_callback_logs (token, user_id, query_params, source_ip, result)
		VALUES ($1, $2, $3::jsonb, NULLIF($4, '')::inet, $5)
	`, params.Get("token"), params.Get("user_id"), raw, sourceIP, result)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
