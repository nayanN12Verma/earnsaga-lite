package callbacks

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-kit/kit/endpoint"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/httpkit"
)

// pubscaleCallbackRequest is what the transport extracts from PubScale's GET request.
type pubscaleCallbackRequest struct {
	Params   url.Values
	SourceIP string
}

func (s *Service) decodeCallbackRequest(_ context.Context, r *http.Request) (any, error) {
	return pubscaleCallbackRequest{Params: r.URL.Query(), SourceIP: s.sourceIP(r)}, nil
}

// makeCallbackEndpoint verifies, deduplicates and credits one PubScale S2S
// callback. Every outcome is written to s2s_callback_logs.
func (s *Service) makeCallbackEndpoint() endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		req := request.(pubscaleCallbackRequest)
		params, sourceIP := req.Params, req.SourceIP
		result := "received"

		if s.whitelistEnabled && !s.ipAllowed(sourceIP) {
			result = "ip_not_allowed"
			s.log(ctx, params, sourceIP, result)
			return nil, httpkit.NewError(http.StatusForbidden, "callback IP is not allowed")
		}

		userID := strings.TrimSpace(params.Get("user_id"))
		value := strings.TrimSpace(params.Get("value"))
		token := strings.TrimSpace(params.Get("token"))
		signature := strings.TrimSpace(params.Get("signature"))
		if userID == "" || value == "" || token == "" || signature == "" {
			result = "missing_parameter"
			s.log(ctx, params, sourceIP, result)
			return nil, httpkit.NewError(http.StatusBadRequest, "user_id, value, token, and signature are required")
		}

		amount, integerValue, err := normalizeValue(value)
		if err != nil {
			result = "invalid_value"
			s.log(ctx, params, sourceIP, result)
			return nil, httpkit.NewError(http.StatusBadRequest, err.Error())
		}
		if !verifySignature(s.secret, userID, integerValue, token, signature) {
			result = "invalid_signature"
			s.log(ctx, params, sourceIP, result)
			return nil, httpkit.NewError(http.StatusForbidden, "invalid signature")
		}

		callbackResult, err := s.credit(ctx, callbackInput{
			UserID:    userID,
			Value:     amount,
			Token:     token,
			OfferRef:  strings.TrimSpace(params.Get("offer_id")),
			GoalValue: strings.TrimSpace(params.Get("goal_value")),
			GoalName:  strings.TrimSpace(params.Get("goal_name")),
		})
		if errors.Is(err, errUnknownUser) {
			result = "user_not_found"
			s.log(ctx, params, sourceIP, result)
			return nil, httpkit.NewError(http.StatusNotFound, "user not found")
		}
		if err != nil {
			result = "credit_failed"
			s.log(ctx, params, sourceIP, result)
			return nil, httpkit.NewError(http.StatusInternalServerError, "unable to credit callback")
		}
		if !callbackResult.Duplicate && s.onCredit != nil {
			// The wallet transaction is already committed. A cache outage must
			// never make PubScale retry and risk a second wallet credit.
			_ = s.onCredit(ctx, userID, callbackResult.Amount)
		}
		if callbackResult.Duplicate {
			result = "duplicate"
		} else {
			result = "credited"
		}
		s.log(ctx, params, sourceIP, result)
		// 2xx is intentional for duplicates: it stops PubScale retrying a
		// callback that has already been safely applied.
		return map[string]any{
			"status":    "ok",
			"duplicate": callbackResult.Duplicate,
		}, nil
	}
}

func (s *Service) Handler() http.Handler {
	return httpkit.Handler("callbacks.pubscale", s.makeCallbackEndpoint(), s.decodeCallbackRequest)
}
