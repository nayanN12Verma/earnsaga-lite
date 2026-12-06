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
npm run dev
```

The frontend is available at `http://localhost:5173`.

## Environment variables

Copy the example files before adding local credentials:

```bash
cp backend/.env.example backend/.env
cp frontend/.env.example frontend/.env
```

Never commit `.env` files, Google client secrets, PubScale secrets, or downloaded
credential JSON files.
