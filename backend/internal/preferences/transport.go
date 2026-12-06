package preferences

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/go-kit/kit/endpoint"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/auth"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/httpkit"
)

type updateRequest struct {
	Action   string `json:"action"`
	Gender   string `json:"gender"`
	AgeGroup string `json:"age_group"`
	Device   string `json:"device"`
}

func decodeEmptyRequest(context.Context, *http.Request) (any, error) { return nil, nil }

func decodeUpdateRequest(_ context.Context, r *http.Request) (any, error) {
	var request updateRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		return nil, httpkit.NewError(http.StatusBadRequest, "invalid JSON body")
	}
	if request.Action != "skip" && request.Action != "complete" {
		return nil, httpkit.NewError(http.StatusBadRequest, "action must be skip or complete")
	}
	if request.Action == "complete" && !validPreferences(request.Gender, request.AgeGroup, request.Device) {
		return nil, httpkit.NewError(http.StatusBadRequest, "invalid preference values")
	}
	return request, nil
}

func (s *Service) makeGetEndpoint() endpoint.Endpoint {
	return func(ctx context.Context, _ any) (any, error) {
		userID, _ := auth.UserIDFromContext(ctx)
		preferences, err := s.Get(ctx, userID)
		if err != nil {
			return nil, httpkit.NewError(http.StatusInternalServerError, "unable to load preferences")
		}
		return preferences, nil
	}
}

func (s *Service) makeUpdateEndpoint() endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		userID, _ := auth.UserIDFromContext(ctx)
		req := request.(updateRequest)
		if err := s.Save(ctx, userID, req.Action, req.Gender, req.AgeGroup, req.Device); err != nil {
			return nil, httpkit.NewError(http.StatusInternalServerError, "unable to save preferences")
		}
		return s.makeGetEndpoint()(ctx, nil)
	}
}

// Handler serves GET (read) and PUT (skip/complete) on /api/preferences.
func (s *Service) Handler() http.Handler {
	get := httpkit.Handler("preferences.get", auth.RequireUser()(s.makeGetEndpoint()), decodeEmptyRequest)
	update := httpkit.Handler("preferences.update", auth.RequireUser()(s.makeUpdateEndpoint()), decodeUpdateRequest)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			get.ServeHTTP(w, r)
		case http.MethodPut:
			update.ServeHTTP(w, r)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
}
