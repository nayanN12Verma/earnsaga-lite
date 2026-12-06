package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	kitlog "github.com/go-kit/log"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/analytics"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/auth"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/callbacks"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/httpkit"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/leaderboard"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/offers"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/preferences"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/pubscale"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/survey"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/wallet"
	"github.com/redis/go-redis/v9"
)

type config struct {
	port           string
	databaseURL    string
	redisURL       string
	frontendURL    string
	googleClientID string
	jwtSecret      string
	jwtTTL         time.Duration
	secureCookies  bool
	pubscaleAppID  string
	pubscalePubKey string
	offerSyncEvery time.Duration
	// Also sync PubScale's sandbox test offers (needed to test a sandbox app end to end).
	includeSandbox             bool
	callbackSecret             string
	callbackIPWhitelistEnabled bool
	callbackAllowedIPs         []string
	trustedProxyHeader         bool
	staticDir                  string
}

func main() {
	_ = godotenv.Load()

	cfg := config{
		port:                       getenv("PORT", "8080"),
		databaseURL:                getenv("DATABASE_URL", "postgres://earnsaga:earnsaga_dev_password@localhost:5433/earnsaga?sslmode=disable"),
		redisURL:                   getenv("REDIS_URL", "redis://localhost:6379/0"),
		frontendURL:                getenv("FRONTEND_URL", "http://localhost:5173"),
		googleClientID:             getenv("GOOGLE_CLIENT_ID", ""),
		jwtSecret:                  getenv("JWT_SECRET", ""),
		jwtTTL:                     parseDuration(getenv("JWT_TTL", "168h"), 7*24*time.Hour),
		secureCookies:              getenv("COOKIE_SECURE", "false") == "true",
		pubscaleAppID:              getenv("PUBSCALE_APP_ID", ""),
		pubscalePubKey:             getenv("PUBSCALE_PUB_KEY", ""),
		offerSyncEvery:             parseDuration(getenv("OFFER_SYNC_INTERVAL", "5m"), 5*time.Minute),
		includeSandbox:             getenv("PUBSCALE_INCLUDE_SANDBOX", "true") == "true",
		callbackSecret:             getenv("PUBSCALE_SECRET_KEY", ""),
		callbackIPWhitelistEnabled: getenv("PUBSCALE_IP_WHITELIST_ENABLED", "false") == "true",
		callbackAllowedIPs:         strings.Split(getenv("PUBSCALE_ALLOWED_IPS", "34.100.236.68,34.100.128.195,34.14.172.7"), ","),
		trustedProxyHeader:         getenv("TRUST_PROXY_HEADERS", "false") == "true",
		staticDir:                  getenv("STATIC_DIR", ""),
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	// go-kit logger used by the endpoint logging middleware (one line per request).
	httpkit.SetLogger(kitlog.With(kitlog.NewLogfmtLogger(os.Stdout), "ts", kitlog.DefaultTimestampUTC))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := pgxpool.New(ctx, cfg.databaseURL)
	if err != nil {
		logger.Error("create postgres pool", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	redisOptions, err := redis.ParseURL(cfg.redisURL)
	if err != nil {
		logger.Error("parse redis url", "error", err)
		os.Exit(1)
	}
	cache := redis.NewClient(redisOptions)
	defer cache.Close()

	leaderboardService := leaderboard.NewService(db, cache)
	if err := leaderboardService.RebuildIfEmpty(ctx); err != nil {
		logger.Error("rebuild leaderboard failed", "error", err)
	}

	authService := auth.NewService(
		db,
		auth.GoogleIDTokenVerifier{},
		cfg.googleClientID,
		cfg.jwtSecret,
		cfg.jwtTTL,
		cfg.secureCookies,
	).WithLoginHook(leaderboardService.CacheProfile)
	analyticsService := analytics.NewService(db)
	offerSync := offers.NewSyncService(db, pubscale.NewClient(cfg.pubscaleAppID, cfg.pubscalePubKey)).
		WithSandbox(cfg.includeSandbox)
	offerList := offers.NewListService(db)
	preferenceService := preferences.NewService(db)
	surveyService := survey.NewService(db)
	callbackService := callbacks.NewService(db, callbacks.Config{
		Secret:             cfg.callbackSecret,
		WhitelistEnabled:   cfg.callbackIPWhitelistEnabled,
		AllowedIPs:         cfg.callbackAllowedIPs,
		TrustedProxyHeader: cfg.trustedProxyHeader,
	}).WithCreditHook(leaderboardService.UpdateCredit)
	walletService := wallet.NewService(db)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", healthHandler(db, cache))
	mux.Handle("POST /api/auth/google", authService.GoogleLoginHandler())
	mux.Handle("GET /api/auth/me", authService.RequireAuth(authService.MeHandler()))
	mux.Handle("POST /api/auth/logout", authService.RequireAuth(authService.LogoutHandler()))
	mux.Handle("GET /api/offers", authService.RequireAuth(offerList.Handler()))
	mux.Handle("GET /api/offers/{id}", authService.RequireAuth(offers.NewDetailService(db).Handler()))
	mux.Handle("POST /api/offers/{id}/start", authService.RequireAuth(offers.NewStartService(db).Handler()))
	mux.Handle("GET /api/callbacks/pubscale", callbackService.Handler())
	mux.Handle("GET /api/wallet", authService.RequireAuth(walletService.BalanceHandler()))
	mux.Handle("GET /api/wallet/transactions", authService.RequireAuth(walletService.TransactionsHandler()))
	mux.Handle("GET /api/leaderboard", authService.RequireAuth(leaderboardService.Handler()))
	mux.Handle("GET /api/leaderboard/stream", authService.RequireAuth(leaderboardService.StreamHandler()))
	mux.Handle("POST /api/events", authService.RequireAuth(analyticsService.EventHandler()))
	mux.Handle("GET /admin/analytics", authService.RequireAdmin(analyticsService.AnalyticsHandler()))
	mux.Handle("GET /api/preferences", authService.RequireAuth(preferenceService.Handler()))
	mux.Handle("PUT /api/preferences", authService.RequireAuth(preferenceService.Handler()))
	mux.Handle("GET /api/survey", authService.RequireAuth(surveyService.GetHandler()))
	mux.Handle("PUT /api/survey", authService.RequireAuth(surveyService.SaveHandler()))
	mux.Handle("POST /api/admin/offers/sync", authService.RequireAdmin(offers.ManualSyncHandler(offerSync)))
	mux.Handle("GET /", rootHandler(cfg.staticDir))

	server := &http.Server{
		Addr:              ":" + cfg.port,
		Handler:           withCORS(mux, cfg.frontendURL),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		logger.Info("backend listening", "port", cfg.port)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server stopped", "error", err)
			stop()
		}
	}()
	go runOfferSync(ctx, offerSync, cfg.offerSyncEvery, logger)

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown", "error", err)
	}
}

func healthHandler(db *pgxpool.Pool, cache *redis.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		dbErr := db.Ping(ctx)
		redisErr := cache.Ping(ctx).Err()
		if dbErr != nil || redisErr != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{
				"status": "degraded",
				"dependencies": map[string]string{
					"postgres": dependencyStatus(dbErr),
					"redis":    dependencyStatus(redisErr),
				},
			})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"status": "ok",
			"dependencies": map[string]string{
				"postgres": "ok",
				"redis":    "ok",
			},
		})
	}
}

// rootHandler serves the built React app when STATIC_DIR is set (production:
// one origin for UI and API, so the session cookie just works). Unknown API
// paths always get a JSON 404 instead of HTML or a fake "running" response.
func rootHandler(staticDir string) http.Handler {
	var files http.Handler
	if staticDir != "" {
		files = http.FileServer(http.Dir(staticDir))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if files == nil || strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/admin/") {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
			return
		}
		files.ServeHTTP(w, r)
	})
}

func withCORS(next http.Handler, frontendURL string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", frontendURL)
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func dependencyStatus(err error) string {
	if err == nil {
		return "ok"
	}
	return "error"
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func getenv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func parseDuration(value string, fallback time.Duration) time.Duration {
	duration, err := time.ParseDuration(value)
	if err != nil || duration <= 0 {
		return fallback
	}
	return duration
}

func runOfferSync(ctx context.Context, syncer *offers.SyncService, interval time.Duration, logger *slog.Logger) {
	for {
		result, err := syncer.Sync(ctx)
		if err != nil {
			logger.Error("PubScale offer sync failed", "error", err)
		} else {
			logger.Info("PubScale offers synchronized",
				"fetched", result.Fetched,
				"upserted", result.Upserted,
				"deactivated", result.Deactivated,
			)
		}

		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
