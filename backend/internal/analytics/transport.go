package analytics

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-kit/kit/endpoint"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/auth"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/httpkit"
)

type analyticsRequest struct {
	From, To time.Time
	GroupBy  string
	OfferIDs []int64
}

func decodeEventRequest(_ context.Context, r *http.Request) (any, error) {
	var request EventRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		return nil, httpkit.NewError(http.StatusBadRequest, "invalid JSON body")
	}
	return request, nil
}

func decodeAnalyticsRequest(_ context.Context, r *http.Request) (any, error) {
	from, to, groupBy, offerIDs, err := parseFilters(r)
	if err != nil {
		return nil, httpkit.NewError(http.StatusBadRequest, err.Error())
	}
	return analyticsRequest{From: from, To: to, GroupBy: groupBy, OfferIDs: offerIDs}, nil
}

func (s *Service) makeEventEndpoint() endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		userID, _ := auth.UserIDFromContext(ctx)
		req := request.(EventRequest)
		if req.UserID != userID {
			return nil, httpkit.NewError(http.StatusForbidden, "event user does not match session")
		}
		occurredAt, err := validateEvent(req)
		if err != nil {
			return nil, httpkit.NewError(http.StatusBadRequest, err.Error())
		}
		if _, err := s.db.Exec(ctx, `
			INSERT INTO events (event_type, offer_id, user_id, occurred_at)
			VALUES ($1, $2, $3, $4)
		`, req.EventType, req.OfferID, userID, occurredAt); err != nil {
			return nil, httpkit.NewError(http.StatusBadRequest, "unable to save event")
		}
		return httpkit.Response{Status: http.StatusAccepted, Body: map[string]string{"status": "accepted"}}, nil
	}
}

func (s *Service) makeAnalyticsEndpoint() endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req := request.(analyticsRequest)
		result, err := s.Aggregate(ctx, req.From, req.To, req.GroupBy, req.OfferIDs)
		if err != nil {
			return nil, httpkit.NewError(http.StatusInternalServerError, "unable to load analytics")
		}
		return result, nil
	}
}

func (s *Service) EventHandler() http.Handler {
	return httpkit.Handler("analytics.event", auth.RequireUser()(s.makeEventEndpoint()), decodeEventRequest)
}

// AnalyticsHandler is wrapped with RequireAdmin in main, so no extra user check here.
func (s *Service) AnalyticsHandler() http.Handler {
	return httpkit.Handler("analytics.report", s.makeAnalyticsEndpoint(), decodeAnalyticsRequest)
}
