package preferences

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/auth"
)

type Preferences struct {
	Gender   string `json:"gender"`
	AgeGroup string `json:"age_group"`
	Device   string `json:"device"`
	Status   string `json:"status"`
}

type Service struct {
	db *pgxpool.Pool
}

func NewService(db *pgxpool.Pool) *Service {
	return &Service{db: db}
}

func (s *Service) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		switch r.Method {
		case http.MethodGet:
			s.get(w, r, userID)
		case http.MethodPut:
			s.update(w, r, userID)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
}

func (s *Service) get(w http.ResponseWriter, r *http.Request, userID string) {
	preferences, err := s.Get(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "unable to load preferences")
		return
	}
	writeJSON(w, http.StatusOK, preferences)
}

func (s *Service) update(w http.ResponseWriter, r *http.Request, userID string) {
	var request struct {
		Action   string `json:"action"`
		Gender   string `json:"gender"`
		AgeGroup string `json:"age_group"`
		Device   string `json:"device"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if request.Action != "skip" && request.Action != "complete" {
		writeError(w, http.StatusBadRequest, "action must be skip or complete")
		return
	}
	if request.Action == "complete" && !validPreferences(request.Gender, request.AgeGroup, request.Device) {
		writeError(w, http.StatusBadRequest, "invalid preference values")
		return
	}

	status := "skipped"
	if request.Action == "complete" {
		status = "completed"
	}
	_, err := s.db.Exec(r.Context(), `
		INSERT INTO user_preferences (user_id, gender, age_group, device, status, updated_at)
		VALUES ($1, COALESCE(NULLIF($2, ''), 'prefer_not_to_say'),
			COALESCE(NULLIF($3, ''), 'prefer_not_to_say'),
			COALESCE(NULLIF($4, ''), 'neither'), $5, NOW())
		ON CONFLICT (user_id) DO UPDATE SET
			gender = CASE WHEN $5 = 'completed' THEN EXCLUDED.gender ELSE user_preferences.gender END,
			age_group = CASE WHEN $5 = 'completed' THEN EXCLUDED.age_group ELSE user_preferences.age_group END,
			device = CASE WHEN $5 = 'completed' THEN EXCLUDED.device ELSE user_preferences.device END,
			status = $5,
			updated_at = NOW()
	`, userID, request.Gender, request.AgeGroup, request.Device, status)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "unable to save preferences")
		return
	}
	s.get(w, r, userID)
}

func (s *Service) Get(ctx context.Context, userID string) (Preferences, error) {
	_, err := s.db.Exec(ctx, `
		INSERT INTO user_preferences (user_id)
		VALUES ($1)
		ON CONFLICT (user_id) DO NOTHING
	`, userID)
	if err != nil {
		return Preferences{}, err
	}
	var result Preferences
	err = s.db.QueryRow(ctx, `
		SELECT gender, age_group, device, status
		FROM user_preferences
		WHERE user_id = $1
	`, userID).Scan(&result.Gender, &result.AgeGroup, &result.Device, &result.Status)
	return result, err
}

func validPreferences(gender, ageGroup, device string) bool {
	return valid(gender, "female", "male", "prefer_not_to_say") &&
		valid(ageGroup, "16_20", "21_29", "30_49", "50_plus", "prefer_not_to_say") &&
		valid(device, "ios", "android", "neither")
}

func valid(value string, allowed ...string) bool {
	for _, item := range allowed {
		if value == item {
			return true
		}
	}
	return false
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
