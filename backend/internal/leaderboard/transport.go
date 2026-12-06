package leaderboard

import (
	"context"
	"net/http"
	"strings"

	"github.com/go-kit/kit/endpoint"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/auth"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/httpkit"
)

type leaderboardRequest struct{ Period Period }

func decodeLeaderboardRequest(_ context.Context, r *http.Request) (any, error) {
	period := Period(strings.ToLower(strings.TrimSpace(r.URL.Query().Get("period"))))
	if period == "" {
		period = PeriodDaily
	}
	return leaderboardRequest{Period: period}, nil
}

func (s *Service) makeLeaderboardEndpoint() endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		userID, _ := auth.UserIDFromContext(ctx)
		result, err := s.Get(ctx, userID, request.(leaderboardRequest).Period)
		if err != nil {
			return nil, httpkit.NewError(http.StatusBadRequest, err.Error())
		}
		return result, nil
	}
}

// Handler serves the ranked snapshot as JSON through a go-kit endpoint.
// StreamHandler (Server-Sent Events) stays a plain http.Handler because a
// long-lived streaming response does not fit the request/response endpoint model.
func (s *Service) Handler() http.Handler {
	return httpkit.Handler("leaderboard.get", auth.RequireUser()(s.makeLeaderboardEndpoint()), decodeLeaderboardRequest)
}
