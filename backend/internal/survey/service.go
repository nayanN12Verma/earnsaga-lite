package survey

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Survey is the optional three-question profile survey. Every answer is
// optional on the wire; the user can also skip the whole survey.
type Survey struct {
	IncentExperience string `json:"incent_experience"`
	VPNUsage         string `json:"vpn_usage"`
	JoinReason       string `json:"join_reason"`
	Status           string `json:"status"`
}

type Service struct {
	db *pgxpool.Pool
}

func NewService(db *pgxpool.Pool) *Service {
	return &Service{db: db}
}

func (s *Service) Get(ctx context.Context, userID string) (Survey, error) {
	if _, err := s.db.Exec(ctx, `
		INSERT INTO user_survey_responses (user_id)
		VALUES ($1)
		ON CONFLICT (user_id) DO NOTHING
	`, userID); err != nil {
		return Survey{}, err
	}

	var result Survey
	err := s.db.QueryRow(ctx, `
		SELECT COALESCE(incent_experience, ''), COALESCE(vpn_usage, ''),
		       COALESCE(join_reason, ''), status
		FROM user_survey_responses
		WHERE user_id = $1
	`, userID).Scan(&result.IncentExperience, &result.VPNUsage, &result.JoinReason, &result.Status)
	return result, err
}

func (s *Service) complete(ctx context.Context, userID, experience, vpn, reason string) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO user_survey_responses
			(user_id, incent_experience, vpn_usage, join_reason, status, updated_at)
		VALUES ($1, $2, $3, $4, 'completed', NOW())
		ON CONFLICT (user_id) DO UPDATE SET
			incent_experience = EXCLUDED.incent_experience,
			vpn_usage = EXCLUDED.vpn_usage,
			join_reason = EXCLUDED.join_reason,
			status = 'completed',
			updated_at = NOW()
	`, userID, experience, vpn, reason)
	return err
}

// skip never overwrites answers that were already completed.
func (s *Service) skip(ctx context.Context, userID string) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO user_survey_responses (user_id, status, updated_at)
		VALUES ($1, 'skipped', NOW())
		ON CONFLICT (user_id) DO UPDATE SET
			status = CASE WHEN user_survey_responses.status = 'completed'
				THEN 'completed' ELSE 'skipped' END,
			updated_at = NOW()
	`, userID)
	return err
}

func validAnswers(experience, vpn, reason string) bool {
	return oneOf(experience, "many_times", "few_times", "never", "not_sure") &&
		oneOf(vpn, "yes", "no") &&
		oneOf(reason, "earn_rewards", "test_system", "other")
}

func oneOf(value string, allowed ...string) bool {
	for _, item := range allowed {
		if value == item {
			return true
		}
	}
	return false
}
