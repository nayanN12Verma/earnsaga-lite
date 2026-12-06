package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/api/idtoken"
)

const sessionCookieName = "earnsaga_session"

type User struct {
	ID        string `json:"id"`
	Email     string `json:"email"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
	IsAdmin   bool   `json:"is_admin"`
}

type GoogleProfile struct {
	Subject       string
	Email         string
	Name          string
	Picture       string
	EmailVerified bool
}

type GoogleTokenVerifier interface {
	Verify(context.Context, string, string) (GoogleProfile, error)
}

type GoogleIDTokenVerifier struct{}

func (GoogleIDTokenVerifier) Verify(ctx context.Context, credential, clientID string) (GoogleProfile, error) {
	payload, err := idtoken.Validate(ctx, credential, clientID)
	if err != nil {
		return GoogleProfile{}, fmt.Errorf("validate Google ID token: %w", err)
	}

	email, _ := payload.Claims["email"].(string)
	name, _ := payload.Claims["name"].(string)
	picture, _ := payload.Claims["picture"].(string)
	emailVerified, _ := payload.Claims["email_verified"].(bool)
	if payload.Subject == "" || email == "" || !emailVerified {
		return GoogleProfile{}, errors.New("Google account is missing a verified identity")
	}

	return GoogleProfile{
		Subject:       payload.Subject,
		Email:         email,
		Name:          name,
		Picture:       picture,
		EmailVerified: emailVerified,
	}, nil
}

type Service struct {
	db             *pgxpool.Pool
	verifier       GoogleTokenVerifier
	googleClientID string
	jwtSecret      []byte
	sessionTTL     time.Duration
	secureCookies  bool
	loginHook      func(context.Context, User) error
}

func NewService(
	db *pgxpool.Pool,
	verifier GoogleTokenVerifier,
	googleClientID string,
	jwtSecret string,
	sessionTTL time.Duration,
	secureCookies bool,
) *Service {
	return &Service{
		db:             db,
		verifier:       verifier,
		googleClientID: googleClientID,
		jwtSecret:      []byte(jwtSecret),
		sessionTTL:     sessionTTL,
		secureCookies:  secureCookies,
	}
}

func (s *Service) WithLoginHook(hook func(context.Context, User) error) *Service {
	s.loginHook = hook
	return s
}

func (s *Service) GoogleLogin(ctx context.Context, credential string) (User, bool, string, error) {
	if strings.TrimSpace(credential) == "" {
		return User{}, false, "", errors.New("Google credential is required")
	}
	if s.googleClientID == "" {
		return User{}, false, "", errors.New("Google authentication is not configured")
	}
	if len(s.jwtSecret) < 32 {
		return User{}, false, "", errors.New("JWT secret must be at least 32 bytes")
	}

	profile, err := s.verifier.Verify(ctx, credential, s.googleClientID)
	if err != nil {
		return User{}, false, "", err
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return User{}, false, "", fmt.Errorf("begin auth transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	user, isNew, err := upsertUser(ctx, tx, profile)
	if err != nil {
		return User{}, false, "", err
	}
	if isNew {
		if _, err := tx.Exec(ctx, `INSERT INTO wallets (user_id) VALUES ($1)`, user.ID); err != nil {
			return User{}, false, "", fmt.Errorf("create wallet: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return User{}, false, "", fmt.Errorf("commit auth transaction: %w", err)
	}
	if s.loginHook != nil {
		// Profile caching is an optimization; a Redis failure must not block login.
		_ = s.loginHook(ctx, user)
	}

	session, err := s.createSession(user)
	if err != nil {
		return User{}, false, "", err
	}
	return user, isNew, session, nil
}

func upsertUser(ctx context.Context, tx pgx.Tx, profile GoogleProfile) (User, bool, error) {
	var user User
	err := tx.QueryRow(ctx, `
		INSERT INTO users (google_sub, email, name, avatar_url, last_login_at)
		VALUES ($1, $2, $3, $4, NOW())
		ON CONFLICT (google_sub) DO NOTHING
		RETURNING id::text, email, name, avatar_url, is_admin
	`, profile.Subject, profile.Email, profile.Name, profile.Picture).
		Scan(&user.ID, &user.Email, &user.Name, &user.AvatarURL, &user.IsAdmin)
	if err == nil {
		return user, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return User{}, false, fmt.Errorf("create user: %w", err)
	}

	err = tx.QueryRow(ctx, `
		UPDATE users
		SET email = $2, name = $3, avatar_url = $4, last_login_at = NOW(), updated_at = NOW()
		WHERE google_sub = $1
		RETURNING id::text, email, name, avatar_url, is_admin
	`, profile.Subject, profile.Email, profile.Name, profile.Picture).
		Scan(&user.ID, &user.Email, &user.Name, &user.AvatarURL, &user.IsAdmin)
	if err != nil {
		return User{}, false, fmt.Errorf("update user: %w", err)
	}
	return user, false, nil
}

func (s *Service) GetUser(ctx context.Context, userID string) (User, error) {
	var user User
	err := s.db.QueryRow(ctx, `
		SELECT id::text, email, name, avatar_url, is_admin
		FROM users
		WHERE id = $1
	`, userID).Scan(&user.ID, &user.Email, &user.Name, &user.AvatarURL, &user.IsAdmin)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, errors.New("user not found")
		}
		return User{}, fmt.Errorf("get user: %w", err)
	}
	return user, nil
}

func (s *Service) createSession(user User) (string, error) {
	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":   user.ID,
		"email": user.Email,
		"iat":   now.Unix(),
		"exp":   now.Add(s.sessionTTL).Unix(),
		"iss":   "earnsaga-lite",
	})
	return token.SignedString(s.jwtSecret)
}

func (s *Service) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil || cookie.Value == "" {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}

		token, err := jwt.Parse(cookie.Value, func(token *jwt.Token) (any, error) {
			if token.Method.Alg() != jwt.SigningMethodHS256.Alg() {
				return nil, errors.New("unexpected signing method")
			}
			return s.jwtSecret, nil
		}, jwt.WithIssuer("earnsaga-lite"))
		if err != nil || !token.Valid {
			writeError(w, http.StatusUnauthorized, "invalid or expired session")
			return
		}

		claims, ok := token.Claims.(jwt.MapClaims)
		userID, subjectOK := claims["sub"].(string)
		if !ok || !subjectOK || userID == "" {
			writeError(w, http.StatusUnauthorized, "invalid session claims")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userIDKey{}, userID)))
	})
}

func (s *Service) RequireAdmin(next http.Handler) http.Handler {
	return s.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID, ok := UserIDFromContext(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		user, err := s.GetUser(r.Context(), userID)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "user not found")
			return
		}
		if !user.IsAdmin {
			writeError(w, http.StatusForbidden, "admin access required")
			return
		}
		next.ServeHTTP(w, r)
	}))
}

func UserIDFromContext(ctx context.Context) (string, bool) {
	userID, ok := ctx.Value(userIDKey{}).(string)
	return userID, ok
}

func (s *Service) GoogleLoginHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Credential string `json:"credential"`
		}
		if err := decodeJSON(r, &request); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}

		user, isNew, session, err := s.GoogleLogin(r.Context(), request.Credential)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "Google authentication failed")
			return
		}

		http.SetCookie(w, &http.Cookie{
			Name:     sessionCookieName,
			Value:    session,
			Path:     "/",
			HttpOnly: true,
			Secure:   s.secureCookies,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   int(s.sessionTTL.Seconds()),
		})
		writeJSON(w, http.StatusOK, map[string]any{
			"user":        user,
			"is_new_user": isNew,
		})
	})
}

func (s *Service) MeHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID, ok := UserIDFromContext(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		user, err := s.GetUser(r.Context(), userID)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "user not found")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"user": user})
	})
}

func (s *Service) LogoutHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{
			Name:     sessionCookieName,
			Value:    "",
			Path:     "/",
			HttpOnly: true,
			Secure:   s.secureCookies,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   -1,
		})
		writeJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
	})
}

type userIDKey struct{}

func decodeJSON(r *http.Request, target any) error {
	defer r.Body.Close()
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(target)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
