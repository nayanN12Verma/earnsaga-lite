# EarnSaga Lite

EarnSaga Lite is a full-stack rewards platform built for the FullStack Assignment.
Users will sign in with Google, browse PubScale offers, complete goals, receive
wallet rewards through S2S callbacks, and see live leaderboard rankings.

## Current status

Phase 1 is in progress:

- React + TypeScript frontend scaffold
- Go backend scaffold
- PostgreSQL and Redis development services
- Initial PostgreSQL schema migration
- `/api/health` dependency check
- Google Sign-In with JWT sessions
- PubScale offer sync, backend search, platform filters, soft onboarding, and an optional 3-question profile survey
- Offer details page and an idempotent "Start Offer" flow (one start per user per offer, PubScale tracking URL with the user's ID)
- Signed PubScale S2S callback with token idempotency, wallet credits, goal completion, and callback audit logs
- Wallet balance and transaction history page with credit/debit filters and pagination
- Redis daily/weekly/all-time leaderboard with UTC resets and authenticated SSE updates
- Admin analytics with secure event ingestion, date/offer filters, CTR, revenue, DAU, and a dashboard at `#/admin`

## PubScale sandbox offers

The provided PubScale app (`38002658`) is a sandbox app. Tracking links of its
normal offers end on PubScale's "offer unavailable" fallback page
(`err_fb_c_02`), so the sync also fetches PubScale's sandbox test offers
(API body `{"sandbox": true}`, links contain `sandbox=true`). They are marked
`is_sandbox`, shown first with a "Test offer" badge, and are the offers to use
for testing Start Offer and S2S callbacks. Set `PUBSCALE_INCLUDE_SANDBOX=false`
to turn this off for a production app.

## Local development

### Requirements

- Go 1.27+
- Node.js 20+
- Docker Desktop

### Start PostgreSQL and Redis

```bash
docker compose up -d postgres redis
docker compose run --rm migrate
```

### Run the backend

```bash
cd backend
go mod tidy
go run ./cmd/server
```

The backend health endpoint is available at `http://localhost:8080/api/health`.
The Docker PostgreSQL database is mapped to host port `5433` so it does not
conflict with an existing local PostgreSQL installation.

### Run the backend tests

Unit tests run without any services. Database integration tests (for example the
concurrent "Start Offer" test) run when `TEST_DATABASE_URL` points to a migrated
PostgreSQL and are skipped otherwise:

```bash
cd backend
TEST_DATABASE_URL='postgres://earnsaga:earnsaga_dev_password@localhost:5433/earnsaga?sslmode=disable' \
  go test -race ./...
```

### Run the frontend

```bash
cd frontend
npm install
npm test
npm run dev
```

The frontend is available at `http://localhost:5173`.

### Callback and wallet testing

PubScale sends a callback to `GET /api/callbacks/pubscale` with
`user_id`, `value`, `token`, and `signature`. The server verifies
`MD5(secret.user_id.int(value).token)`, credits the wallet inside a database
transaction, and returns `200` for both a new callback and a safe duplicate.
Optional callback IP protection is controlled by
`PUBSCALE_IP_WHITELIST_ENABLED`; it is disabled in local development.

After signing in, open `#/wallet` or use the Wallet chip in the top navigation
to see the current Coins balance and chronological transactions.

For local testing, run the signed callback simulator with a real user UUID:

```bash
cd backend
chmod +x scripts/simulate_callback.sh
./scripts/simulate_callback.sh USER_UUID 9.99 unique-token OFFER_ID GOAL_VALUE
```

The same token can be sent again to verify that it returns `duplicate: true`
without adding coins a second time.

### Leaderboard

Open `#/leaderboard` to see Daily, Weekly, and All-Time rankings. Scores are
stored in Redis sorted sets; the daily key changes at UTC midnight and the
weekly key changes each Sunday at UTC midnight. The page opens an authenticated
SSE stream and updates without a refresh when a reward is credited.

### Analytics

Offer cards send one impression event after at least 50% becomes visible.
Starting an offer sends a click event, and an authenticated session sends a
page-view event. Only the logged-in user's own UUID can be used for an event.
The admin dashboard is available at `#/admin`; the backend endpoint is
`GET /admin/analytics` and requires `is_admin = true` in PostgreSQL.

## Environment variables

Copy the example files before adding local credentials:

```bash
cp backend/.env.example backend/.env
cp frontend/.env.example frontend/.env
```

Never commit `.env` files, Google client secrets, PubScale secrets, or downloaded
credential JSON files.

GitHub Actions runs the same backend race/coverage tests, frontend Vitest tests,
and production build on every push and pull request.
