# EarnSaga Lite

A simplified rewards platform: users sign in with Google, browse PubScale offers,
start them, and receive coins in a wallet through PubScale server-to-server (S2S)
callbacks, with a real-time leaderboard and an admin analytics dashboard.

**Live app:** https://earnsaga-lite-m7qm.onrender.com
(Render free tier. A 5-minute health ping keeps it awake, but if the very first
request after a long idle period is slow, wait up to about 30 seconds and reload.)

## Quick guide for reviewers

1. Open the live app and click **Sign in with Google** (any Google account works;
   a new user and wallet are created on first login).
2. Browse **Offers**, use the search box (the search runs on the backend), and open
   an offer to see its goals.
3. PubScale's sandbox feed is used. Offers marked **Test offer** are PubScale's
   sandbox offers and are the ones to try. Click **Start Offer**; you are sent to
   the advertiser URL with your user ID substituted for `{your_user_id}`. Starting
   the same offer again just shows its current state ("In Progress").
4. When PubScale completes a goal it calls
   `GET /api/callbacks/pubscale` (signature `MD5(secret.user_id.int(value).token)`).
   The callback is idempotent per `token`, credits the wallet, and marks the goal
   completed. Check **Wallet** (balance + transaction history) and **Leaderboard**
   (daily / weekly / all-time, updates live without a refresh).
5. **Admin analytics:** `naydarbar@gmail.com` is an admin. After signing in with that
   account, open **Analytics** in the top navigation (`#/admin`). The data is served by
   `GET /admin/analytics`; the frontend sends events to `POST /api/events`.
   Other users get `403`.
6. To run the automated tests locally, see [Run the tests](#run-the-tests). The same
   tests run in GitHub Actions on every push.

## Tech stack

| Layer | Choice |
|---|---|
| Frontend | React 19 + TypeScript + Vite, plain CSS |
| Backend | Go 1.27, **go-kit** (endpoint + HTTP transport + logging), `net/http` method routing, `pgx`, `golang-jwt`, `go-redis` |
| Database | PostgreSQL 16 (Neon in production), migrations with `golang-migrate` |
| Cache / realtime | Redis 7 (Upstash in production): sorted sets + Pub/Sub + SSE |
| Auth | Google ID token verified by the backend, then an HS256 JWT in an httpOnly cookie |
| Tests | Go `testing` (unit + real PostgreSQL/Redis integration), Vitest + React Testing Library |
| CI | GitHub Actions (backend race + coverage, frontend tests + build) |
| Deploy | One Docker image (React build + Go API) on Render; UI and API share one origin |

## Architecture

```
Browser (React)  ──cookie JWT──►  Go API  ──►  PostgreSQL (users, offers, goals,
     ▲  SSE                          │            transactions, wallets, events, logs)
     └──────────── leaderboard ◄─────┼──►  Redis (sorted sets + Pub/Sub)
                                     ▲
PubScale ──GET /api/callbacks/pubscale──┘   (signed S2S callback)
PubScale Offer API ◄── sync every 5 min ──── Go API
```

## Backend structure (go-kit)

Every module follows go-kit's three layers:

| Layer | Where | Responsibility |
|---|---|---|
| Service | `internal/<module>/service.go` | Business logic and SQL; no HTTP types |
| Endpoint | `internal/<module>/transport.go` (`make...Endpoint`) | `func(ctx, request) (response, error)` wrapping one service call |
| Transport | `internal/<module>/transport.go` (`decode...Request`) and `internal/httpkit` | Decode the HTTP request; encode the JSON response or error |

`internal/httpkit` holds the shared pieces: a typed `Error` (status + public
message), a `Response` type for custom status/headers (for example `Set-Cookie`),
the JSON encoders, a go-kit logging endpoint middleware, and `Handler(...)`, which
builds a `kithttp.Server`. Authentication is split in two: `RequireAuth` (HTTP
middleware that validates the JWT cookie) and `auth.RequireUser()` (endpoint
middleware that requires a user in the context).

## Requirements → implementation → tests

| # | Requirement | Where | Automated tests |
|---|---|---|---|
| 1 | Google sign-in, create-or-return user, JWT, protected routes | `internal/auth` | `flow`: `TestAuthHTTPEndpoints`, `TestLoginCreatesOneUserAndOneWallet`, `TestCompleteUserJourney` (401 without login) |
| 2 | Fetch PubScale sandbox offers, store, re-sync without duplicates | `internal/pubscale`, `internal/offers/sync.go` | `pubscale`: `TestFetchSandboxSendsSandboxFlagAndMarksOffers`; `offers`: `TestResyncUpdatesWithoutDuplicatesAndDeactivatesMissing`, `TestOfferIsActive` |
| 3 | Active offers only, backend search by name | `internal/offers/list.go` | `flow`: `TestCompleteUserJourney` (search), `offers`: `TestPagination*`, `TestOfferIsActive` |
| 4 | Offer details: name, icon, description, payout, goals; CTA states | `internal/offers/detail.go`, `OfferDetailPage.tsx` | `flow`: `TestCompleteUserJourney`, `TestOfferAndWalletEdgeCases`; `offers`: `TestCleanInstructions`; frontend: `OfferCTA` tests |
| 5 | Start Offer: one per user, `{your_user_id}` replaced, repeat start is not an error | `internal/offers/start.go` | `offers`: `TestStartOfferIsIdempotent`, `TestStartOfferConcurrentRequestsCreateOneRow`, `TestBuildTrackingURL*`, `TestStartOfferErrors`, `TestStartedOfferStaysVisibleAfterDeactivation` |
| 6 | S2S callback: signature `MD5(secret.user_id.int(value).token)`, token idempotency, wallet credit, goal completed, 2xx, optional IP whitelist | `internal/callbacks` | `callbacks`: `TestSignatureUsesSecretDotsAndTruncatedIntegerValue`, `TestCallbackCreditsWalletGoalAndIsIdempotent`, `TestCallbackRejectsBadSignatureAndUnknownUser`, `TestCallbackConcurrentSameTokenCreditsOnce`; `flow`: `TestCompleteUserJourney` |
| 7 | Wallet: balance + transaction history (filters, pagination) | `internal/wallet` | `flow`: `TestCompleteUserJourney`, `TestOfferAndWalletEdgeCases` |
| 8 | Leaderboard: daily/weekly(Sunday)/all-time UTC, top 50, Redis sorted sets, real-time | `internal/leaderboard`, `LeaderboardPage.tsx` | `leaderboard`: `TestPeriodKeysUseUTCAndSundayWeekStart`, `TestWeekStartForSundayIsSameDay`, `TestUpdateCreditWritesThreeSortedSetsAndGetReturnsTop50`; frontend: `LeaderboardPage` test; `flow` |
| 9 | Analytics: `/api/events` ingestion, admin-only `/admin/analytics` (date/offer, impressions, clicks, revenue, DAU) | `internal/analytics`, `AdminAnalyticsPage.tsx` | `analytics`: `TestValidateEvent`, `TestParseFilters`, `TestAggregateMetricsAndFilters`; `flow`: `TestCompleteUserJourney` (events, 403 for non-admin) |
| 10 | Automated tests for all features | `*_test.go`, `*.test.tsx` | Full-journey tests in `backend/internal/flow`; CI runs everything |
| Extra | Onboarding preferences and optional survey | `internal/preferences`, `internal/survey` | `flow`: `TestOnboardingAndSurveyCanBeCompletedOrSkipped` |

Backend statement coverage across `internal/...` is about **72%**
(`go test -coverpkg=./internal/... ./...`).

## Design decisions

- **Active offer:** it has a tracking URL, at least one goal, and no exhausted
  conversion cap. Offers that leave the PubScale feed are soft-deactivated, never
  deleted, so users' history stays intact.
- **Sandbox app:** the provided app (`38002658`) is a sandbox app whose normal
  tracking links end on PubScale's "offer unavailable" page (`err_fb_c_02`).
  The sync therefore also fetches PubScale's sandbox test offers
  (`{"sandbox": true}`). They are flagged `is_sandbox`, shown first with a
  "Test offer" badge, and are the offers to use for testing. Set
  `PUBSCALE_INCLUDE_SANDBOX=false` for a real production app.
- **Idempotency:** `transactions.callback_token` is `UNIQUE` and the insert uses
  `ON CONFLICT DO NOTHING`, so PubScale's retries never credit twice, even when
  they arrive concurrently. Duplicates still return `200`.
- **Money:** stored as `NUMERIC`. Signatures use the integer part of `value`, as
  the PubScale documentation requires, and are compared in constant time.
- **Callback is one transaction:** user check, transaction insert, wallet update,
  goal progress and offer status commit together or not at all. Every callback is
  written to `s2s_callback_logs` with its outcome.
- **Leaderboard:** Redis sorted sets with date-keyed keys (daily and weekly keys
  roll over at UTC midnight and Sunday UTC midnight), cached profiles, and
  Pub/Sub feeding an authenticated SSE stream. Rebuilt from PostgreSQL on startup
  if Redis is empty. The leaderboard page does not query PostgreSQL per request.
- **One origin:** in production the Go server also serves the built React app, so
  the httpOnly session cookie needs no CORS exceptions.
- **Analytics:** an event's `user_id` must match the session, so users cannot
  record events for someone else. Impressions fire once per card when at least
  50% is visible.

## Admin access

Admins are created manually in the database, as required:

```sql
UPDATE users SET is_admin = TRUE WHERE email = 'you@example.com';
```

Then open **Analytics** in the top navigation (`#/admin`).

## PubScale callback configuration

In the PubScale dashboard (App `38002658` only), the S2S callback is set to:

```
https://earnsaga-lite-m7qm.onrender.com/api/callbacks/pubscale
```

with the default parameters `value`, `user_id`, `token`, `signature` plus the
custom parameters `offer_id` and `goal_value`. The Test Callback tool returned
`200`, and the reward appeared in the wallet and on the leaderboard.

The PubScale dashboard used for this assignment is shared, so only one callback
URL can exist at a time; the last person to save it wins.

## Local development

Requirements: Go 1.27+, Node.js 20+, Docker Desktop.

```bash
docker compose up -d postgres redis
docker compose run --rm migrate

cp backend/.env.example backend/.env      # then fill in the credentials
cp frontend/.env.example frontend/.env

cd backend && go run ./cmd/server          # http://localhost:8080/api/health
cd frontend && npm install && npm run dev  # http://localhost:5173
```

PostgreSQL is mapped to host port `5433` to avoid clashing with a local install.

### Run the tests

```bash
cd backend
TEST_DATABASE_URL='postgres://earnsaga:earnsaga_dev_password@localhost:5433/earnsaga?sslmode=disable' \
TEST_REDIS_URL='redis://localhost:6379/0' \
  go test -race ./...

cd ../frontend && npm test
```

Database and Redis tests are skipped when `TEST_DATABASE_URL` or Redis are not
available. The re-sync test restores the offers it deactivates, so it is safe on a
development database.

### Simulate a PubScale callback locally

```bash
cd backend
./scripts/simulate_callback.sh USER_UUID 9.99 unique-token OFFER_ID GOAL_VALUE
```

Sending the same token again returns `duplicate: true` without adding coins.

## Deployment

`render.yaml` and the root `Dockerfile` build one image: the React build is copied
next to the Go binary, and the container applies migrations (`golang-migrate`)
before starting the server. Production uses Neon (PostgreSQL), Upstash (Redis),
and Render. Required environment variables are listed in `render.yaml` and
`backend/.env.example`. The Google client ID is injected at container start, so no
secret is baked into the image. Never commit `.env` files or PubScale secrets.

## Known limitations

- The leaderboard Server-Sent Events stream is a plain `http.Handler`, not a go-kit
  endpoint, because a long-lived streaming response does not fit go-kit's
  request/response endpoint model. All other API routes use go-kit.
- There is no browser end-to-end (Playwright) suite; end-to-end behaviour is
  covered by the integration tests in `backend/internal/flow` against real
  PostgreSQL and Redis.
- The optional PubScale IP whitelist is implemented (without a dedicated
  automated test) and disabled in production: behind Render's proxy the client IP in `X-Forwarded-For` cannot be
  trusted without extra proxy configuration. Signature verification and token
  idempotency still protect the endpoint.
- The Render free tier sleeps when idle; a health ping keeps it awake.
