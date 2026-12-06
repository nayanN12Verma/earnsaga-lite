package auth

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/go-kit/kit/endpoint"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/httpkit"
)

// RequireUser is go-kit endpoint middleware: the wrapped endpoint only runs
// when the request context carries an authenticated user ID.
func RequireUser() endpoint.Middleware {
	return func(next endpoint.Endpoint) endpoint.Endpoint {
		return func(ctx context.Context, request any) (any, error) {
			if _, ok := UserIDFromContext(ctx); !ok {
				return nil, httpkit.NewError(http.StatusUnauthorized, "authentication required")
			}
			return next(ctx, request)
		}
	}
}

type googleLoginRequest struct {
	Credential string `json:"credential"`
}

func decodeGoogleLoginRequest(_ context.Context, r *http.Request) (any, error) {
	defer r.Body.Close()
	var request googleLoginRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&request); err != nil {
		return nil, httpkit.NewError(http.StatusBadRequest, "invalid JSON body")
	}
	return request, nil
}

func decodeEmptyRequest(context.Context, *http.Request) (any, error) { return nil, nil }

func (s *Service) sessionCookie(value string, maxAge int) string {
	return (&http.Cookie{
		Name:     sessionCookieName,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.secureCookies,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	}).String()
}

func (s *Service) makeGoogleLoginEndpoint() endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		user, isNew, session, err := s.GoogleLogin(ctx, request.(googleLoginRequest).Credential)
		if err != nil {
			return nil, httpkit.NewError(http.StatusUnauthorized, "Google authentication failed")
		}
		header := http.Header{}
		header.Add("Set-Cookie", s.sessionCookie(session, int(s.sessionTTL.Seconds())))
		return httpkit.Response{
			Status: http.StatusOK,
			Header: header,
			Body:   map[string]any{"user": user, "is_new_user": isNew},
		}, nil
	}
}

func (s *Service) makeMeEndpoint() endpoint.Endpoint {
	return func(ctx context.Context, _ any) (any, error) {
		userID, _ := UserIDFromContext(ctx)
		user, err := s.GetUser(ctx, userID)
		if err != nil {
			return nil, httpkit.NewError(http.StatusUnauthorized, "user not found")
		}
		return map[string]any{"user": user}, nil
	}
}

func (s *Service) makeLogoutEndpoint() endpoint.Endpoint {
	return func(context.Context, any) (any, error) {
		header := http.Header{}
		header.Add("Set-Cookie", s.sessionCookie("", -1))
		return httpkit.Response{
			Status: http.StatusOK,
			Header: header,
			Body:   map[string]string{"status": "logged_out"},
		}, nil
	}
}

func (s *Service) GoogleLoginHandler() http.Handler {
	return httpkit.Handler("auth.google_login", s.makeGoogleLoginEndpoint(), decodeGoogleLoginRequest)
}

func (s *Service) MeHandler() http.Handler {
	return httpkit.Handler("auth.me", RequireUser()(s.makeMeEndpoint()), decodeEmptyRequest)
}

func (s *Service) LogoutHandler() http.Handler {
	return httpkit.Handler("auth.logout", s.makeLogoutEndpoint(), decodeEmptyRequest)
}
