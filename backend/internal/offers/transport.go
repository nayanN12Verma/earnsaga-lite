package offers

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-kit/kit/endpoint"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/auth"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/httpkit"
)

// ---- list ----

type listRequest struct {
	Search   string
	Platform string
	Page     int
	Limit    int
}

func decodeListRequest(_ context.Context, r *http.Request) (any, error) {
	search := strings.TrimSpace(r.URL.Query().Get("search"))
	if len(search) > 100 {
		return nil, httpkit.NewError(http.StatusBadRequest, "search is too long")
	}
	platform := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("platform")))
	if platform == "all" {
		platform = ""
	}
	if platform != "" && platform != "android" && platform != "ios" && platform != "web" {
		return nil, httpkit.NewError(http.StatusBadRequest, "platform must be android, ios, web, or all")
	}
	page, limit, err := pagination(r)
	if err != nil {
		return nil, httpkit.NewError(http.StatusBadRequest, err.Error())
	}
	return listRequest{Search: search, Platform: platform, Page: page, Limit: limit}, nil
}

func (s *ListService) makeListEndpoint() endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		userID, _ := auth.UserIDFromContext(ctx)
		req := request.(listRequest)
		response, err := s.List(ctx, userID, req.Search, req.Platform, req.Page, req.Limit)
		if err != nil {
			return nil, httpkit.NewError(http.StatusInternalServerError, "unable to load offers")
		}
		return response, nil
	}
}

func (s *ListService) Handler() http.Handler {
	return httpkit.Handler("offers.list", auth.RequireUser()(s.makeListEndpoint()), decodeListRequest)
}

// ---- detail and start share the {id} path parameter ----

type offerIDRequest struct{ OfferID int64 }

func decodeOfferIDRequest(_ context.Context, r *http.Request) (any, error) {
	offerID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || offerID < 1 {
		return nil, httpkit.NewError(http.StatusBadRequest, "invalid offer id")
	}
	return offerIDRequest{OfferID: offerID}, nil
}

func (s *DetailService) makeDetailEndpoint() endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		userID, _ := auth.UserIDFromContext(ctx)
		detail, err := s.Get(ctx, userID, request.(offerIDRequest).OfferID)
		if errors.Is(err, ErrOfferNotFound) {
			return nil, httpkit.NewError(http.StatusNotFound, "offer not found")
		}
		if err != nil {
			return nil, httpkit.NewError(http.StatusInternalServerError, "unable to load offer")
		}
		return detail, nil
	}
}

func (s *DetailService) Handler() http.Handler {
	return httpkit.Handler("offers.detail", auth.RequireUser()(s.makeDetailEndpoint()), decodeOfferIDRequest)
}

func (s *StartService) makeStartEndpoint() endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		userID, _ := auth.UserIDFromContext(ctx)
		result, err := s.Start(ctx, userID, request.(offerIDRequest).OfferID)
		switch {
		case errors.Is(err, ErrOfferNotFound):
			return nil, httpkit.NewError(http.StatusNotFound, "offer not found")
		case errors.Is(err, ErrOfferUnavailable):
			return nil, httpkit.NewError(http.StatusConflict, "this offer is no longer available")
		case err != nil:
			return nil, httpkit.NewError(http.StatusInternalServerError, "unable to start offer")
		}
		// A repeat start is not an error: we return the saved state with 200.
		return result, nil
	}
}

func (s *StartService) Handler() http.Handler {
	return httpkit.Handler("offers.start", auth.RequireUser()(s.makeStartEndpoint()), decodeOfferIDRequest)
}

// ---- admin manual sync ----

func decodeEmptyRequest(context.Context, *http.Request) (any, error) { return nil, nil }

func makeSyncEndpoint(syncer *SyncService) endpoint.Endpoint {
	return func(ctx context.Context, _ any) (any, error) {
		result, err := syncer.Sync(ctx)
		if err != nil {
			return httpkit.Response{
				Status: http.StatusBadGateway,
				Body:   map[string]any{"error": err.Error()},
			}, nil
		}
		return result, nil
	}
}

func ManualSyncHandler(syncer *SyncService) http.Handler {
	return httpkit.Handler("offers.manual_sync", makeSyncEndpoint(syncer), decodeEmptyRequest)
}
