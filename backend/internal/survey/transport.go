package survey

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/go-kit/kit/endpoint"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/auth"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/httpkit"
)

type saveRequest struct {
	Action           string `json:"action"`
	IncentExperience string `json:"incent_experience"`
	VPNUsage         string `json:"vpn_usage"`
	JoinReason       string `json:"join_reason"`
}

func decodeEmptyRequest(context.Context, *http.Request) (any, error) { return nil, nil }

func decodeSaveRequest(_ context.Context, r *http.Request) (any, error) {
	var request saveRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&request); err != nil {
		return nil, httpkit.NewError(http.StatusBadRequest, "invalid JSON body")
	}
	return request, nil
}

func (s *Service) makeGetEndpoint() endpoint.Endpoint {
	return func(ctx context.Context, _ any) (any, error) {
		userID, _ := auth.UserIDFromContext(ctx)
		result, err := s.Get(ctx, userID)
		if err != nil {
			return nil, httpkit.NewError(http.StatusInternalServerError, "unable to load survey")
		}
		return result, nil
	}
}

func (s *Service) makeSaveEndpoint() endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		userID, _ := auth.UserIDFromContext(ctx)
		req := request.(saveRequest)
		switch req.Action {
		case "skip":
			if err := s.skip(ctx, userID); err != nil {
				return nil, httpkit.NewError(http.StatusInternalServerError, "unable to save survey")
			}
		case "complete":
			if !validAnswers(req.IncentExperience, req.VPNUsage, req.JoinReason) {
				return nil, httpkit.NewError(http.StatusBadRequest, "invalid survey answers")
			}
			if err := s.complete(ctx, userID, req.IncentExperience, req.VPNUsage, req.JoinReason); err != nil {
				return nil, httpkit.NewError(http.StatusInternalServerError, "unable to save survey")
			}
		default:
			return nil, httpkit.NewError(http.StatusBadRequest, "action must be skip or complete")
		}
		return s.makeGetEndpoint()(ctx, nil)
	}
}

func (s *Service) GetHandler() http.Handler {
	return httpkit.Handler("survey.get", auth.RequireUser()(s.makeGetEndpoint()), decodeEmptyRequest)
}

func (s *Service) SaveHandler() http.Handler {
	return httpkit.Handler("survey.save", auth.RequireUser()(s.makeSaveEndpoint()), decodeSaveRequest)
}
