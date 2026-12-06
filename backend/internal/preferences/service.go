package preferences

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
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

// Save stores the onboarding result. "skip" never overwrites answers the user
// already gave; "complete" replaces them.
func (s *Service) Save(ctx context.Context, userID, action, gender, ageGroup, device string) error {
	status := "skipped"
	if action == "complete" {
		status = "completed"
	}
	_, err := s.db.Exec(ctx, `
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
	`, userID, gender, ageGroup, device, status)
	return err
}
