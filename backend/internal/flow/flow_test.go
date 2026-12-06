package flow

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/analytics"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/auth"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/callbacks"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/leaderboard"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/offers"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/preferences"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/survey"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/wallet"
	"github.com/redis/go-redis/v9"
)

const (
	testSecret = "flow-test-pubscale-secret"
	jwtSecret  = "flow-test-jwt-secret-with-at-least-32-bytes"
)

// fakeVerifier stands in for Google: the credential text is the user's email.
type fakeVerifier struct{}

func (fakeVerifier) Verify(_ context.Context, credential, _ string) (auth.GoogleProfile, error) {
	if credential == "invalid" {
		return auth.GoogleProfile{}, fmt.Errorf("invalid Google credential")
	}
	return auth.GoogleProfile{
		Subject:       "sub-" + credential,
		Email:         credential,
		Name:          "Flow " + credential,
		EmailVerified: true,
	}, nil
}

type harness struct {
	t      *testing.T
	db     *pgxpool.Pool
	cache  *redis.Client
	server *httptest.Server
	auth   *auth.Service
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping full-flow integration test")
	}
	redisURL := os.Getenv("TEST_REDIS_URL")
	if redisURL == "" {
		redisURL = "redis://localhost:6379/0"
	}

	db, err := pgxpool.New(context.Background(), dbURL)
	if err != nil {
		t.Fatalf("connect database: %v", err)
	}
	t.Cleanup(db.Close)

	options, err := redis.ParseURL(redisURL)
	if err != nil {
		t.Fatalf("parse redis url: %v", err)
	}
	cache := redis.NewClient(options)
	if err := cache.Ping(context.Background()).Err(); err != nil {
		t.Skipf("Redis is not available: %v", err)
	}
	t.Cleanup(func() { _ = cache.Close() })

	board := leaderboard.NewService(db, cache)
	authService := auth.NewService(db, fakeVerifier{}, "client-id", jwtSecret, time.Hour, false).
		WithLoginHook(board.CacheProfile)
	callbackService := callbacks.NewService(db, callbacks.Config{Secret: testSecret}).
		WithCreditHook(board.UpdateCredit)

	mux := http.NewServeMux()
	mux.Handle("POST /api/auth/google", authService.GoogleLoginHandler())
	mux.Handle("GET /api/auth/me", authService.RequireAuth(authService.MeHandler()))
	mux.Handle("POST /api/auth/logout", authService.LogoutHandler())
	mux.Handle("GET /api/offers", authService.RequireAuth(offers.NewListService(db).Handler()))
	mux.Handle("GET /api/offers/{id}", authService.RequireAuth(offers.NewDetailService(db).Handler()))
	mux.Handle("POST /api/offers/{id}/start", authService.RequireAuth(offers.NewStartService(db).Handler()))
	mux.Handle("GET /api/callbacks/pubscale", callbackService.Handler())
	mux.Handle("GET /api/wallet", authService.RequireAuth(wallet.NewService(db).BalanceHandler()))
	mux.Handle("GET /api/wallet/transactions", authService.RequireAuth(wallet.NewService(db).TransactionsHandler()))
	mux.Handle("GET /api/leaderboard", authService.RequireAuth(board.Handler()))
	mux.Handle("GET /api/preferences", authService.RequireAuth(preferences.NewService(db).Handler()))
	mux.Handle("PUT /api/preferences", authService.RequireAuth(preferences.NewService(db).Handler()))
	mux.Handle("GET /api/survey", authService.RequireAuth(survey.NewService(db).GetHandler()))
	mux.Handle("PUT /api/survey", authService.RequireAuth(survey.NewService(db).SaveHandler()))
	mux.Handle("POST /api/events", authService.RequireAuth(analytics.NewService(db).EventHandler()))
	mux.Handle("GET /admin/analytics", authService.RequireAdmin(analytics.NewService(db).AnalyticsHandler()))

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &harness{t: t, db: db, cache: cache, server: server, auth: authService}
}

type session struct {
	user   auth.User
	cookie string
}

func (h *harness) login(email string) session {
	h.t.Helper()
	user, _, token, err := h.auth.GoogleLogin(context.Background(), email)
	if err != nil {
		h.t.Fatalf("login %s: %v", email, err)
	}
	h.t.Cleanup(func() { h.removeUser(user.ID) })
	return session{user: user, cookie: "earnsaga_session=" + token}
}

func (h *harness) removeUser(userID string) {
	ctx := context.Background()
	for _, statement := range []string{
		`DELETE FROM user_goal_progress WHERE user_id = $1`,
		`DELETE FROM user_offers WHERE user_id = $1`,
		`DELETE FROM transactions WHERE user_id = $1`,
		`DELETE FROM s2s_callback_logs WHERE user_id = $1::text`,
		`DELETE FROM events WHERE user_id = $1`,
		`DELETE FROM user_survey_responses WHERE user_id = $1`,
		`DELETE FROM user_preferences WHERE user_id = $1`,
		`DELETE FROM wallets WHERE user_id = $1`,
		`DELETE FROM users WHERE id = $1`,
	} {
		_, _ = h.db.Exec(ctx, statement, userID)
	}
	now := time.Now().UTC()
	weekStart := now.AddDate(0, 0, -int(now.Weekday()))
	_ = h.cache.ZRem(ctx, "lb:alltime", userID).Err()
	_ = h.cache.ZRem(ctx, "lb:daily:"+now.Format("2006-01-02"), userID).Err()
	_ = h.cache.ZRem(ctx, "lb:weekly:"+weekStart.Format("2006-01-02"), userID).Err()
	_ = h.cache.Del(ctx, "leaderboard:user:"+userID).Err()
}

func (h *harness) seedOffer(name string) (offerID int64, goalID int64, goalValue string) {
	h.t.Helper()
	ctx := context.Background()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	goalValue = "goal-" + suffix
	if err := h.db.QueryRow(ctx, `
		INSERT INTO offers (pubscale_offer_id, name, os, payout_coins, tracking_url, is_active)
		VALUES ($1, $2, 'web', 100, 'https://track.test/click?user_id={your_user_id}', TRUE)
		RETURNING id
	`, "flow-offer-"+suffix, name).Scan(&offerID); err != nil {
		h.t.Fatalf("insert offer: %v", err)
	}
	if err := h.db.QueryRow(ctx, `
		INSERT INTO offer_goals (offer_id, pubscale_goal_id, goal_value, title, instructions, reward_coins, display_order)
		VALUES ($1, $2, $3, 'Finish the quiz', 'Open it<br>Answer all', 100, 1)
		RETURNING id
	`, offerID, "flow-goal-"+suffix, goalValue).Scan(&goalID); err != nil {
		h.t.Fatalf("insert goal: %v", err)
	}
	h.t.Cleanup(func() {
		_, _ = h.db.Exec(ctx, `DELETE FROM events WHERE offer_id = $1`, offerID)
		_, _ = h.db.Exec(ctx, `DELETE FROM offer_goals WHERE offer_id = $1`, offerID)
		_, _ = h.db.Exec(ctx, `DELETE FROM offers WHERE id = $1`, offerID)
	})
	return offerID, goalID, goalValue
}

func (h *harness) do(method, path, cookie string, body any) (int, []byte) {
	h.t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			h.t.Fatalf("encode body: %v", err)
		}
		reader = strings.NewReader(string(encoded))
	}
	request, err := http.NewRequest(method, h.server.URL+path, reader)
	if err != nil {
		h.t.Fatalf("new request: %v", err)
	}
	if cookie != "" {
		request.Header.Set("Cookie", cookie)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		h.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	return response.StatusCode, data
}

func decode(t *testing.T, data []byte, target any) {
	t.Helper()
	if err := json.Unmarshal(data, target); err != nil {
		t.Fatalf("decode %s: %v", string(data), err)
	}
}

func (h *harness) callbackURL(userID, value, token, offerID, goalValue string) string {
	integer := strings.SplitN(value, ".", 2)[0]
	query := url.Values{}
	query.Set("user_id", userID)
	query.Set("value", value)
	query.Set("token", token)
	query.Set("signature", callbacks.Signature(testSecret, userID, integer, token))
	if offerID != "" {
		query.Set("offer_id", offerID)
		query.Set("goal_value", goalValue)
	}
	return "/api/callbacks/pubscale?" + query.Encode()
}

// TestCompleteUserJourney walks the assignment's whole story against real
// PostgreSQL and Redis: login -> search -> details -> start -> S2S callback ->
// wallet -> leaderboard -> analytics.
func TestCompleteUserJourney(t *testing.T) {
	h := newHarness(t)
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	offerName := "Journey Offer " + suffix
	offerID, _, goalValue := h.seedOffer(offerName)

	user := h.login("journey-" + suffix + "@example.test")
	admin := h.login("admin-" + suffix + "@example.test")
	if _, err := h.db.Exec(context.Background(), `UPDATE users SET is_admin = TRUE WHERE id = $1`, admin.user.ID); err != nil {
		t.Fatalf("make admin: %v", err)
	}

	// Unauthenticated requests are rejected.
	if status, _ := h.do("GET", "/api/offers", "", nil); status != http.StatusUnauthorized {
		t.Fatalf("offers without login = %d, want 401", status)
	}

	// The new user starts with an empty wallet.
	var balance struct{ Balance float64 }
	status, body := h.do("GET", "/api/wallet", user.cookie, nil)
	decode(t, body, &balance)
	if status != http.StatusOK || balance.Balance != 0 {
		t.Fatalf("initial wallet = %d %s", status, body)
	}

	// Backend search finds the offer; the offer is active and has one goal.
	var list offers.ListResponse
	status, body = h.do("GET", "/api/offers?search="+url.QueryEscape(offerName), user.cookie, nil)
	decode(t, body, &list)
	if status != http.StatusOK || list.Total != 1 || list.Offers[0].ID != offerID || list.Offers[0].GoalCount != 1 {
		t.Fatalf("search result = %d %s", status, body)
	}

	// Details: goals, sanitised instructions, not started.
	var detail offers.OfferDetail
	status, body = h.do("GET", fmt.Sprintf("/api/offers/%d", offerID), user.cookie, nil)
	decode(t, body, &detail)
	if status != http.StatusOK || detail.Status != "not_started" || len(detail.Goals) != 1 ||
		detail.Goals[0].Instructions != "Open it\nAnswer all" {
		t.Fatalf("detail = %d %s", status, body)
	}

	// Start twice: one row, same tracking URL, no error the second time.
	var first, second offers.StartResult
	status, body = h.do("POST", fmt.Sprintf("/api/offers/%d/start", offerID), user.cookie, nil)
	decode(t, body, &first)
	if status != http.StatusOK || first.AlreadyStarted ||
		first.TrackingURL != "https://track.test/click?user_id="+user.user.ID {
		t.Fatalf("first start = %d %s", status, body)
	}
	status, body = h.do("POST", fmt.Sprintf("/api/offers/%d/start", offerID), user.cookie, nil)
	decode(t, body, &second)
	if status != http.StatusOK || !second.AlreadyStarted || second.TrackingURL != first.TrackingURL {
		t.Fatalf("second start = %d %s", status, body)
	}

	// Analytics events: own user is accepted, someone else's is not.
	eventBody := map[string]any{
		"event_type": "impression", "offer_id": offerID,
		"user_id": user.user.ID, "timestamp": time.Now().UTC().Format(time.RFC3339Nano),
	}
	if status, body = h.do("POST", "/api/events", user.cookie, eventBody); status != http.StatusAccepted {
		t.Fatalf("own event = %d %s", status, body)
	}
	eventBody["event_type"] = "click"
	if status, body = h.do("POST", "/api/events", user.cookie, eventBody); status != http.StatusAccepted {
		t.Fatalf("click event = %d %s", status, body)
	}
	eventBody["user_id"] = admin.user.ID
	if status, _ = h.do("POST", "/api/events", user.cookie, eventBody); status != http.StatusForbidden {
		t.Fatalf("event for another user = %d, want 403", status)
	}

	// The S2S callback: bad signature is rejected, a valid one credits once.
	token := "journey-token-" + suffix
	bad := h.callbackURL(user.user.ID, "100", token, fmt.Sprint(offerID), goalValue)
	bad = strings.Replace(bad, "signature=", "signature=0", 1)
	if status, _ = h.do("GET", bad, "", nil); status != http.StatusForbidden {
		t.Fatalf("bad signature = %d, want 403", status)
	}
	good := h.callbackURL(user.user.ID, "100", token, fmt.Sprint(offerID), goalValue)
	for attempt := 1; attempt <= 3; attempt++ {
		status, body = h.do("GET", good, "", nil)
		if status != http.StatusOK {
			t.Fatalf("callback attempt %d = %d %s", attempt, status, body)
		}
	}

	// Wallet: credited exactly once, one transaction referencing offer + goal.
	status, body = h.do("GET", "/api/wallet", user.cookie, nil)
	decode(t, body, &balance)
	if status != http.StatusOK || balance.Balance != 100 {
		t.Fatalf("wallet after callback = %d %s", status, body)
	}
	var history wallet.TransactionResponse
	status, body = h.do("GET", "/api/wallet/transactions?type=credit", user.cookie, nil)
	decode(t, body, &history)
	if status != http.StatusOK || history.Total != 1 || history.Transactions[0].OfferName != offerName ||
		history.Transactions[0].GoalTitle != "Finish the quiz" || history.Transactions[0].Type != "credit" {
		t.Fatalf("transactions = %d %s", status, body)
	}

	// Goal is completed and, since it was the only goal, so is the offer.
	status, body = h.do("GET", fmt.Sprintf("/api/offers/%d", offerID), user.cookie, nil)
	decode(t, body, &detail)
	if status != http.StatusOK || detail.Status != "completed" || !detail.Goals[0].Completed {
		t.Fatalf("detail after callback = %d %s", status, body)
	}

	// Leaderboard (Redis) shows the user in all three timeframes.
	for _, period := range []string{"daily", "weekly", "alltime"} {
		var board leaderboard.Response
		status, body = h.do("GET", "/api/leaderboard?period="+period, user.cookie, nil)
		decode(t, body, &board)
		if status != http.StatusOK || board.MyRank < 1 || board.MyCoins != 100 {
			t.Fatalf("%s leaderboard = %d %s", period, status, body)
		}
	}

	// Analytics: admin sees the numbers, normal users get 403.
	today := time.Now().UTC().Format("2006-01-02")
	path := fmt.Sprintf("/admin/analytics?from=%s&to=%s&offer_ids=%d&group_by=offer", today, today, offerID)
	if status, _ = h.do("GET", path, user.cookie, nil); status != http.StatusForbidden {
		t.Fatalf("analytics as normal user = %d, want 403", status)
	}
	var report analytics.AnalyticsResponse
	status, body = h.do("GET", path, admin.cookie, nil)
	decode(t, body, &report)
	if status != http.StatusOK || report.Totals.Impressions != 1 || report.Totals.Clicks != 1 ||
		report.Totals.Revenue != 100 || report.Totals.DAU != 1 {
		t.Fatalf("analytics = %d %s", status, body)
	}
}

func TestCallbackRejectsMissingParametersAndUnknownUser(t *testing.T) {
	h := newHarness(t)
	if status, _ := h.do("GET", "/api/callbacks/pubscale", "", nil); status != http.StatusBadRequest {
		t.Fatalf("missing params = %d, want 400", status)
	}
	unknown := h.callbackURL("00000000-0000-0000-0000-000000000000", "10", "unknown-"+fmt.Sprint(time.Now().UnixNano()), "", "")
	if status, _ := h.do("GET", unknown, "", nil); status != http.StatusNotFound {
		t.Fatalf("unknown user = %d, want 404", status)
	}
}

func TestOnboardingAndSurveyCanBeCompletedOrSkipped(t *testing.T) {
	h := newHarness(t)
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	user := h.login("prefs-" + suffix + "@example.test")

	var prefs struct {
		Status string `json:"status"`
		Device string `json:"device"`
	}
	status, body := h.do("GET", "/api/preferences", user.cookie, nil)
	decode(t, body, &prefs)
	if status != http.StatusOK || prefs.Status != "pending" {
		t.Fatalf("initial preferences = %d %s", status, body)
	}
	status, body = h.do("PUT", "/api/preferences", user.cookie, map[string]string{"action": "skip"})
	decode(t, body, &prefs)
	if status != http.StatusOK || prefs.Status != "skipped" {
		t.Fatalf("skip preferences = %d %s", status, body)
	}
	status, body = h.do("PUT", "/api/preferences", user.cookie, map[string]string{
		"action": "complete", "gender": "female", "age_group": "21_29", "device": "android",
	})
	decode(t, body, &prefs)
	if status != http.StatusOK || prefs.Status != "completed" || prefs.Device != "android" {
		t.Fatalf("complete preferences = %d %s", status, body)
	}
	if status, _ = h.do("PUT", "/api/preferences", user.cookie, map[string]string{"action": "complete", "gender": "x"}); status != http.StatusBadRequest {
		t.Fatalf("invalid preferences = %d, want 400", status)
	}

	var result struct {
		Status string `json:"status"`
	}
	status, body = h.do("PUT", "/api/survey", user.cookie, map[string]string{"action": "skip"})
	decode(t, body, &result)
	if status != http.StatusOK || result.Status != "skipped" {
		t.Fatalf("skip survey = %d %s", status, body)
	}
	status, body = h.do("PUT", "/api/survey", user.cookie, map[string]string{
		"action": "complete", "incent_experience": "never", "vpn_usage": "no", "join_reason": "earn_rewards",
	})
	decode(t, body, &result)
	if status != http.StatusOK || result.Status != "completed" {
		t.Fatalf("complete survey = %d %s", status, body)
	}
	// Skipping later never erases a completed survey.
	status, body = h.do("PUT", "/api/survey", user.cookie, map[string]string{"action": "skip"})
	decode(t, body, &result)
	if status != http.StatusOK || result.Status != "completed" {
		t.Fatalf("skip after complete = %d %s", status, body)
	}
}

func TestLoginCreatesOneUserAndOneWallet(t *testing.T) {
	h := newHarness(t)
	email := fmt.Sprintf("login-%d@example.test", time.Now().UnixNano())
	first := h.login(email)
	user, isNew, _, err := h.auth.GoogleLogin(context.Background(), email)
	if err != nil || isNew || user.ID != first.user.ID {
		t.Fatalf("second login = %+v, new=%v, err=%v", user, isNew, err)
	}
	var wallets int
	if err := h.db.QueryRow(context.Background(), `SELECT COUNT(*) FROM wallets WHERE user_id = $1`, user.ID).Scan(&wallets); err != nil || wallets != 1 {
		t.Fatalf("wallets = %d, err = %v", wallets, err)
	}
}

func TestAuthHTTPEndpoints(t *testing.T) {
	h := newHarness(t)
	email := fmt.Sprintf("http-login-%d@example.test", time.Now().UnixNano())

	// A bad Google credential never creates a session.
	if status, _ := h.do("POST", "/api/auth/google", "", map[string]string{"credential": "invalid"}); status != http.StatusUnauthorized {
		t.Fatalf("invalid credential = %d, want 401", status)
	}
	if status, _ := h.do("POST", "/api/auth/google", "", "not-an-object"); status != http.StatusBadRequest {
		t.Fatalf("malformed login body = %d, want 400", status)
	}

	// A valid login sets an httpOnly session cookie.
	payload, _ := json.Marshal(map[string]string{"credential": email})
	response, err := http.Post(h.server.URL+"/api/auth/google", "application/json", strings.NewReader(string(payload)))
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	defer response.Body.Close()
	var loginBody struct {
		User      auth.User `json:"user"`
		IsNewUser bool      `json:"is_new_user"`
	}
	data, _ := io.ReadAll(response.Body)
	decode(t, data, &loginBody)
	t.Cleanup(func() { h.removeUser(loginBody.User.ID) })
	if response.StatusCode != http.StatusOK || !loginBody.IsNewUser || loginBody.User.Email != email {
		t.Fatalf("login = %d %s", response.StatusCode, data)
	}
	var sessionCookie *http.Cookie
	for _, cookie := range response.Cookies() {
		if cookie.Name == "earnsaga_session" {
			sessionCookie = cookie
		}
	}
	if sessionCookie == nil || !sessionCookie.HttpOnly || sessionCookie.Value == "" {
		t.Fatalf("session cookie missing or not httpOnly: %+v", sessionCookie)
	}
	cookie := "earnsaga_session=" + sessionCookie.Value

	// /me returns the user for a valid session.
	var me struct {
		User auth.User `json:"user"`
	}
	status, body := h.do("GET", "/api/auth/me", cookie, nil)
	decode(t, body, &me)
	if status != http.StatusOK || me.User.ID != loginBody.User.ID || me.User.IsAdmin {
		t.Fatalf("me = %d %s", status, body)
	}

	// Missing, garbage and forged tokens are all rejected.
	for name, c := range map[string]string{
		"no cookie": "",
		"garbage":   "earnsaga_session=not-a-jwt",
		"forged":    "earnsaga_session=eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJ4In0.invalid",
	} {
		if status, _ := h.do("GET", "/api/auth/me", c, nil); status != http.StatusUnauthorized {
			t.Fatalf("%s = %d, want 401", name, status)
		}
	}

	// Normal users cannot reach admin analytics.
	if status, _ := h.do("GET", "/admin/analytics", cookie, nil); status != http.StatusForbidden {
		t.Fatalf("admin as normal user = %d, want 403", status)
	}

	// Logout expires the cookie.
	logout, err := http.Post(h.server.URL+"/api/auth/logout", "application/json", nil)
	if err != nil {
		t.Fatalf("logout: %v", err)
	}
	defer logout.Body.Close()
	cleared := false
	for _, c := range logout.Cookies() {
		if c.Name == "earnsaga_session" && c.MaxAge < 0 {
			cleared = true
		}
	}
	if logout.StatusCode != http.StatusOK || !cleared {
		t.Fatalf("logout = %d, cleared=%v", logout.StatusCode, cleared)
	}
}

func TestOfferAndWalletEdgeCases(t *testing.T) {
	h := newHarness(t)
	user := h.login(fmt.Sprintf("edge-%d@example.test", time.Now().UnixNano()))

	if status, _ := h.do("GET", "/api/offers/99999999", user.cookie, nil); status != http.StatusNotFound {
		t.Fatalf("unknown offer = %d, want 404", status)
	}
	if status, _ := h.do("GET", "/api/offers/abc", user.cookie, nil); status != http.StatusBadRequest {
		t.Fatalf("bad offer id = %d, want 400", status)
	}
	if status, _ := h.do("POST", "/api/offers/99999999/start", user.cookie, nil); status != http.StatusNotFound {
		t.Fatalf("start unknown offer = %d, want 404", status)
	}
	if status, _ := h.do("GET", "/api/wallet/transactions?limit=0", user.cookie, nil); status != http.StatusBadRequest {
		t.Fatalf("bad limit = %d, want 400", status)
	}
	if status, _ := h.do("GET", "/api/leaderboard?period=yearly", user.cookie, nil); status != http.StatusBadRequest {
		t.Fatalf("bad period = %d, want 400", status)
	}
}
