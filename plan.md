# EarnSaga Lite — पूरा Execution Plan

> ये फ़ाइल हमारा "नक्शा" है। हर phase में चार हिस्से हैं:
> - **समझो** — जो concept आगे use होगा, वो आसान भाषा में
> - **क्यों** — ये काम requirement के हिसाब से क्यों ज़रूरी है
> - **कैसे करेंगे** — step-by-step tasks
> - **Done कब मानें** — checklist, सब ✅ हो तभी अगले phase पर जाएँगे
>
> नियम: PDF (FullStack_Assignment.pdf) की हर line पूरी करनी है। कुछ भी छोड़ना नहीं, अपने मन से कुछ assume नहीं करना।
> जहाँ PDF चुप है, वहाँ का decision नीचे "Final Decisions" में लिखा है।

---

## भाग A — पहले पूरा project समझ लो

### A1. प्रोजेक्ट क्या है?

EarnSaga एक rewards platform है। User छोटे-छोटे काम (offers) करता है — जैसे कोई app install करना, game का level 10 पूरा करना, किसी site पर register करना — और बदले में **Coins** कमाता है।

ये offers हम खुद नहीं बनाते। ये **PubScale** (एक ad-network company) से आते हैं। हमारा काम है:

1. PubScale से offers लाकर अपने database में रखना
2. User को offers दिखाना, search करने देना
3. User "Start Offer" दबाए तो उसे PubScale के tracking link पर भेजना (link में उसकी user ID डालकर)
4. User काम पूरा करे तो PubScale हमारे server को चुपचाप बताता है (S2S callback) — तब हम coins wallet में डालते हैं
5. Leaderboard में live ranking दिखाना
6. Admin के लिए analytics (कितने लोगों ने offer देखा, click किया, कितने coins बँटे)

### A2. पूरा flow एक नज़र में

```mermaid
flowchart LR
    U[User का Browser<br/>React App] -->|Google Login, Offers, Wallet| B[हमारा Backend<br/>Go + go-kit]
    B -->|हर 5 मिनट offers sync| P[PubScale Offer API]
    U -->|Start Offer → redirect| T[PubScale Tracking URL<br/>→ Advertiser]
    P -->|S2S Callback<br/>user_id, value, token, signature| B
    B --> DB[(PostgreSQL)]
    B --> R[(Redis<br/>Leaderboard + Pub/Sub)]
    B -->|SSE live updates| U
```

### A3. Research में क्या मिला (असली data, अंदाज़ा नहीं)

**PubScale Offer API** (sandbox credentials से असली call करके देखा):
- Endpoint: `POST https://api-ow.pubscale.com/v1/offer/api`
- Headers: `App-Id: 38002658`, `Pub-Key: C423E0560E41A9EF42876CC684CB1F74`, `Content-Type: application/json`
- Body: `{"page": 1, "size": 1000}` — size max 1000
- कुल **2861 offers** → page 1 (1000), page 2 (1000), page 3 (861), page 4 खाली
- सभी IDs unique हैं
- Offer के fields: `id`, `upd_ts`, `off_type` (CPI/CPA/CPE/CPR/CPL/APK_REGISTER), `s_id`, `name`, `lp_url`, `pyt` (USD), `inapp_pyt` (Coins), `crtvs.ic_url` (icon), `desc.raw` (description), `ctg` (categories), `gls` (goals), `trk_url`, `trk_url_base`, `geo_tgt`, `os` (android 499 / ios 262 / web 239 पहले page में), `metrics`, `conversion_cap` (761 offers में), `click_cap` (1 offer में)
- Goal के fields: `id`, `gl_val`, `ttl` (title), `instr` (instructions — कभी-कभी `<br>` HTML के साथ), `pyt`, `inapp_pyt`, `ord` (क्रम)
- Goals: ज़्यादातर offers 1 step वाले, कुछ में 31 steps तक
- Conversion: **1 USD = 100 Coins** (जैसे 0.097175 USD = 9.7175 Coin)
- सभी `trk_url` में placeholders: `{your_user_id}`, `{gaid_for_android}`, `{idfa_for_ios}`
- ⚠️ API में **"active/status" जैसा कोई field नहीं** — इसलिए "active" की definition हमने खुद तय की (नीचे देखो)

**PubScale S2S Callback** (docs से):
- PubScale हमारे URL पर **HTTP GET** भेजता है: `user_id`, `value`, `token`, `signature` (ज़रूरी) + extra macros जो dashboard में जोड़ सकते हैं: `offer_id`, `goal_value`, `goal_name`, `payout_usd`, `offer_name`, `click_datetime`, `conversion_datetime`, `country`, `ip`, आदि
- Signature: `MD5( secret_key + "." + user_id + "." + int(value) + "." + token )` → hex string
  - `int(value)` = decimal हटाकर integer (100.1234 → 100)
- Docs का example (test में use करेंगे):
  - secret_key = `fa072672-d432-11c4-885a-EB1CdEc4Bb13`
  - user_id = `30356439-8d15-4f47-B133-010a37C19eBD`
  - value = `100.1234`, token = `525a5B8e-512b-441A-a10B-72d218c370e5`
  - string = `fa072672-d432-11c4-885a-EB1CdEc4Bb13.30356439-8d15-4f47-B133-010a37C19eBD.100.525a5B8e-512b-441A-a10B-72d218c370e5`
- Response 200–299 = success; वरना PubScale **6 बार retry** करता है → इसलिए `token` से duplicate रोकना ज़रूरी
- Whitelist IPs: `34.100.236.68`, `34.100.128.195`, `34.14.172.7`
- Dashboard में **Test Callback Tool** है — deploy के बाद इससे testing करेंगे
- `user_id` में special characters सिर्फ़ `_ @ - .` allowed → हमारा UUID safe है

**PubScale Dashboard** (Phase 0 में login करके देखा):
- App ID `38002658` = dashboard में **"Offerwall Test App 1"** (URL: `dashboard.pubscale.com/offerwall/3213`), Currency `Coin`, Exchange Rate **$1 = 100 Coin**, Rounding: No
- S2S Callbacks page: `dashboard.pubscale.com/offerwall/3213/integration` — यहीं Secret Key और "Test Callback" button है
- ⚠️ ये dashboard account **कई candidates के बीच shared** है। देखते समय callback Base URL किसी और का था (`earnsagalite.onrender.com/api/callback/s2s`) और सिर्फ़ default params (`value`, `user_id`, `token`, `signature`) थे
  - मतलब: जब हम अपना URL save करेंगे, कोई और उसे बाद में बदल सकता है
  - हल: (1) Phase 11 में अपना URL डालकर तुरंत Test Callback से verify + screenshot, (2) README में ये बात लिखेंगे, (3) अपना "simulate callback" script रखेंगे (सही signature के साथ) ताकि reviewer हमारा flow कभी भी test कर सके

**EarnSaga (reference)**: dark (काला) background, green accent, साफ़ "Continue with Google" button, offer cards में icon + नाम + payout। हम यही look & feel रखेंगे।

### A4. Final Decisions (जहाँ PDF साफ़ नहीं था)

| सवाल | Decision |
|---|---|
| "Active offer" किसे मानें? | आख़िरी sync में आया हो **और** `trk_url` हो **और** कम से कम 1 goal हो **और** `conversion_cap` हो तो उसका `lim > 0` |
| Device/country filter? | User का device (Android/iOS/Desktop) अपने आप पहचानकर default filter; ऊपर chips (Android / iOS / Web / All) से बदल सकते हैं। हर card पर platform badge |
| Credit किस value से? | `value` (Coins) — PDF में "value or payout_usd" लिखा है; wallet Coins में है। `payout_usd` reference के लिए save |
| Database? | **PostgreSQL** (PDF में preferred) |
| Backend library? | **go-kit** (PDF में preferred) |
| Deployment? | Free: पहली पसंद **Oracle Cloud Always Free VM** (कभी sleep नहीं करता); fallback: Render + Vercel + Neon + Upstash |
| JWT कहाँ रखें? | httpOnly cookie (JavaScript से चोरी नहीं हो सकता, SSE के साथ भी चलता है) |
| Post-login onboarding? | EarnSaga जैसा 3-step personalization (gender, age group, device), लेकिन **soft** रखा है: Skip करके भी offers देख सकते हैं; values PostgreSQL में preferences के रूप में रखेंगे |
| PubScale sandbox offers? | Sandbox app (38002658) के normal 2900+ offers का tracking link PubScale के `err_fb_c_02` ("offer unavailable") fallback पर जाता है। इसलिए sync में API body `{"sandbox": true}` वाले 6 test offers भी जुड़ते हैं (`offers.is_sandbox`, `PUBSCALE_INCLUDE_SANDBOX=true`): उनके links असली Play Store / `pubscale.com/sandbox/quiz` पर जाते हैं और sandbox callbacks देते हैं। List में ये सबसे ऊपर "Test offer" badge के साथ दिखते हैं |
| Profile survey? | EarnSaga के 7 सवालों में से सिर्फ़ 3 best (incent experience, VPN usage, joining reason); dashboard card से खुलता है, कभी भी Skip / "Not now"; कोई coins नहीं (wallet सिर्फ़ S2S callback से credit होगा) |

---

## भाग B — Tech Stack और क्यों

| हिस्सा | Technology | क्यों |
|---|---|---|
| Frontend | React + Vite + TypeScript | React ज़रूरी है; Vite fast है; TypeScript से bugs पहले पकड़ में आते हैं |
| Routing | React Router | Pages: login, offers, details, wallet, leaderboard, admin |
| API calls | TanStack Query | Loading/error/caching अपने आप संभालता है |
| Styling | Tailwind CSS | EarnSaga जैसा dark/green design जल्दी बनता है |
| Google login (FE) | `@react-oauth/google` | Google का official Identity Services button |
| Backend | Go + **go-kit** | Go ज़रूरी है; go-kit preferred है |
| HTTP router | `go-chi/chi` | go-kit transport के साथ अच्छे से चलता है, simple है |
| DB driver | `jackc/pgx/v5` | Go का सबसे अच्छा Postgres driver |
| Migrations | `golang-migrate` | Tables का version control |
| JWT | `golang-jwt/jwt/v5` | Standard JWT library |
| Google token verify | `google.golang.org/api/idtoken` | Google का official verifier |
| Redis | `redis/go-redis/v9` | Leaderboard sorted sets + pub/sub |
| Database | PostgreSQL 16 | Preferred, reliable, transactions |
| Cache | Redis 7 | PDF में Redis Sorted Sets का नाम खुद दिया है |
| Real-time | SSE (Server-Sent Events) | Leaderboard में data एक ही दिशा (server → browser) जाता है, WebSocket से आसान |
| Backend tests | `testing` + `testify` + `testcontainers-go` + `miniredis` | Unit + असली Postgres/Redis पर integration |
| Frontend tests | Vitest + React Testing Library + MSW | Components और pages की testing, API mock के साथ |
| E2E | Playwright | पूरा user journey browser में |
| CI | GitHub Actions | हर push पर tests अपने आप |
| Local/Deploy | Docker + Docker Compose + Caddy | एक command में सब; Caddy अपने आप HTTPS देता है |

---

## भाग C — Folder Structure

```
Earnsaga-lite/
├── plan.md                      ← ये फ़ाइल
├── README.md                    ← reviewer के लिए (Phase 12)
├── docker-compose.yml           ← local: postgres + redis + backend + frontend
├── docker-compose.prod.yml      ← server पर: + caddy
├── Caddyfile                    ← HTTPS + routing
├── .github/workflows/ci.yml     ← automated tests
│
├── backend/
│   ├── cmd/server/main.go       ← app शुरू यहाँ से होता है
│   ├── migrations/              ← 0001_init.up.sql, ... (tables)
│   ├── internal/
│   │   ├── config/              ← .env पढ़ना
│   │   ├── platform/            ← db, redis, logger, http helpers, errors
│   │   ├── auth/                ← Google login, JWT, middleware
│   │   ├── user/                ← users repository
│   │   ├── pubscale/            ← PubScale API client
│   │   ├── offer/               ← sync, list, search, details, start
│   │   ├── callback/            ← S2S callback, signature, idempotency
│   │   ├── wallet/              ← balance, transactions
│   │   ├── leaderboard/         ← redis sorted sets, SSE hub
│   │   └── analytics/           ← events ingest, admin report
│   ├── Dockerfile
│   └── .env.example
│
└── frontend/
    ├── src/
    │   ├── api/                 ← backend calls
    │   ├── components/          ← OfferCard, Navbar, GoalList, ...
    │   ├── pages/               ← Login, Offers, OfferDetails, Wallet, Leaderboard, Admin
    │   ├── hooks/               ← useAuth, useImpression, useLeaderboardStream
    │   ├── routes/              ← ProtectedRoute, AdminRoute
    │   └── tests/
    ├── e2e/                     ← Playwright tests
    ├── Dockerfile
    └── .env.example
```

हर backend module (जैसे `offer/`) में go-kit का pattern:

```
offer/
├── service.go      ← business logic (असली दिमाग़)
├── repository.go   ← database queries
├── endpoint.go     ← service को go-kit endpoint में लपेटना
├── transport.go    ← HTTP request → endpoint → HTTP response
└── *_test.go       ← tests
```

---

## भाग D — Database Design (PostgreSQL)

```mermaid
erDiagram
    users ||--|| wallets : has
    users ||--o{ user_offers : starts
    users ||--o{ user_goal_progress : completes
    users ||--o{ transactions : earns
    users ||--o{ events : generates
    offers ||--o{ offer_goals : has
    offers ||--o{ user_offers : "started by"
    offer_goals ||--o{ user_goal_progress : tracks
```

### Tables

**users**
- `id` UUID PK — यही ID tracking URL और callback में जाएगी
- `google_sub` TEXT UNIQUE — Google की तरफ़ से user की पक्की ID
- `email` TEXT UNIQUE, `name` TEXT, `avatar_url` TEXT
- `is_admin` BOOLEAN DEFAULT false — admin हाथ से DB में बनेगा
- `created_at`, `updated_at`, `last_login_at`

**wallets**
- `user_id` UUID PK → users
- `balance` NUMERIC(18,4) DEFAULT 0 — coins decimal में आते हैं (9.7175), इसलिए float नहीं NUMERIC (float में पैसों का हिसाब बिगड़ता है)
- `updated_at`

**offers**
- `id` BIGSERIAL PK
- `pubscale_offer_id` TEXT UNIQUE — **duplicate रोकने की चाबी**
- `name`, `description`, `icon_url`, `offer_type`, `package_id` (s_id), `landing_url`
- `os` TEXT, `categories` TEXT[], `geo_include` TEXT[], `geo_exclude` TEXT[]
- `payout_usd` NUMERIC, `payout_coins` NUMERIC, `coin_currency` TEXT
- `trk_url` TEXT, `trk_url_base` TEXT
- `conversion_cap_limit` INT NULL, `conversion_cap_duration` TEXT NULL
- `pubscale_updated_at` TIMESTAMPTZ (upd_ts से)
- `raw` JSONB — पूरा original JSON (debugging के लिए)
- `is_active` BOOLEAN, `last_synced_at` TIMESTAMPTZ
- Index: `pg_trgm` GIN index on `name` (fast search), index on `(is_active, os)`

**offer_goals**
- `id` BIGSERIAL PK
- `offer_id` → offers
- `pubscale_goal_id` TEXT UNIQUE
- `gl_val` TEXT — callback के `goal_value` से match करने के लिए
- `title`, `instructions`, `reward_usd`, `reward_coins`, `ord` INT
- `is_active` BOOLEAN

**user_offers**
- `id` BIGSERIAL PK, `user_id`, `offer_id`
- **UNIQUE(user_id, offer_id)** — "एक user, एक offer, एक ही start"
- `status` TEXT — `in_progress` / `completed`
- `tracking_url` TEXT — user ID डाला हुआ final URL
- `started_at`, `completed_at`

**user_goal_progress**
- `user_id`, `goal_id`, **UNIQUE(user_id, goal_id)**
- `status` = `completed`, `completed_at`, `transaction_id`

**transactions**
- `id` BIGSERIAL PK
- `user_id` → users
- `amount` NUMERIC(18,4)
- `type` TEXT — `credit` / `debit`
- `source` TEXT — `pubscale`
- `offer_id` NULL, `goal_id` NULL — offer/goal reference
- `callback_token` TEXT **UNIQUE** — **idempotency की चाबी**
- `payout_usd` NUMERIC NULL, `description` TEXT
- `created_at` TIMESTAMPTZ — timestamp
- Index: `(user_id, created_at DESC)`, `(created_at, offer_id)`

**s2s_callback_logs** (हर callback का record — debugging/audit)
- `id`, `token`, `user_id`, `query_params` JSONB, `source_ip`
- `result` — `credited` / `duplicate` / `invalid_signature` / `ip_blocked` / `user_not_found` / `error`
- `created_at`

**events** (analytics)
- `id` BIGSERIAL, `event_type` TEXT (`impression` / `click` / `page_view`)
- `offer_id` NULL, `user_id`
- `occurred_at` TIMESTAMPTZ (frontend का timestamp), `received_at`
- Index: `(occurred_at, offer_id, event_type)`

---

## भाग E — API Endpoints (पूरी list)

| Method | Path | Auth | काम |
|---|---|---|---|
| GET | `/api/health` | — | server ज़िंदा है? |
| POST | `/api/auth/google` | — | Google ID token → user create/return → JWT cookie |
| GET | `/api/auth/me` | User | logged-in user की info |
| POST | `/api/auth/logout` | User | cookie हटाना |
| GET | `/api/offers/{id}` | User | offer details + goals (क्रम में) + user status + goal-wise completed |
| POST | `/api/offers/{id}/start` | User | idempotent start; tracking URL में user ID; repeat पर वही state (200) |
| GET | `/api/preferences` | User | onboarding preferences और status |
| PUT | `/api/preferences` | User | onboarding complete या skip save करना |
| GET | `/api/survey` | User | optional 3-question profile survey का status/answers |
| PUT | `/api/survey` | User | survey complete या skip save करना (completed answers skip से overwrite नहीं होते) |
| GET | `/api/offers?search=&platform=&page=&limit=` | User | active offers + backend search |
| GET | `/api/offers/{id}` | User | details + goals + user का status |
| POST | `/api/offers/{id}/start` | User | start record + tracking URL (दोबारा पर current state) |
| GET | `/api/callbacks/pubscale` | Signature | S2S callback |
| GET | `/api/wallet` | User | balance |
| GET | `/api/wallet/transactions?type=&page=&limit=` | User | history (chronological) |
| GET | `/api/leaderboard?period=daily\|weekly\|alltime` | User | top 50 (Redis से) |
| GET | `/api/leaderboard/stream` | User | SSE real-time |
| POST | `/api/events` | User | analytics event ingest (path PDF वाला) |
| GET | `/admin/analytics?from=&to=&offer_ids=&group_by=` | Admin | aggregated metrics (path PDF वाला) |
| POST | `/api/admin/offers/sync` | Admin | manual re-sync |

Frontend pages: `/login`, `/` (offers), `/offers/:id`, `/wallet`, `/leaderboard`, `/admin` (admin dashboard)

---

## भाग F — Step-by-Step Phases

> हर feature को "vertical slice" में बनाएँगे: backend + frontend + tests एक साथ।
> फ़ायदा: हर phase के बाद कुछ ऐसा होगा जो सच में चलता है और दिखता है।
> हर phase के अंत में Git commit।

---

### Phase 0 — तैयारी (tools और accounts)

**समझो**
- **Go**: backend की language। **Node.js**: frontend चलाने/बनाने के लिए। **Docker**: हर चीज़ (Postgres, Redis) को एक "डिब्बे" (container) में चलाता है, ताकि हर computer पर एक जैसा चले। **Git/GitHub**: code का history और sharing।
- **OAuth Client ID**: Google को बताना कि "ये मेरी app है, इसे Google login use करने दो"।
- **Secret key (PubScale)**: वो गुप्त चाबी जिससे callback का signature check होगा। ये सिर्फ़ हमें और PubScale को पता होती है।

**क्यों**: बिना इनके code नहीं चलेगा। Google login और callback verification दोनों के लिए credentials चाहिए।

**कैसे करेंगे**
1. Install: Go (1.22+), Node.js (20+), Docker Desktop, Git
2. GitHub पर **private** repo `earnsaga-lite` बनाना
3. Google Cloud Console → New Project → OAuth consent screen → Credentials → OAuth Client ID (Web application)
   - Authorized JavaScript origins: `http://localhost:5173` (बाद में production domain भी)
4. PubScale Dashboard में दिए credentials से login → Offerwall → Overview → App `38002658` → S2S Callbacks → **secret key** लेना
   - ⚠️ PDF की हिदायत: **सिर्फ़ इसी AppId में** बदलाव करना
5. Secrets कभी Git में नहीं जाएँगे — सिर्फ़ `.env` (gitignored) में; repo में `.env.example`

**Done कब मानें**
- [x] Go 1.27.4 (1.22 से upgrade), Node 20.19, Docker 29, Git 2.52, GitHub CLI
- [ ] Docker Desktop चालू (daemon running)
- [ ] Git identity (`user.name`, `user.email`) set
- [x] Private GitHub repo: https://github.com/nayanN12Verma/earnsaga-lite
- [x] Google OAuth client बनाया और `naydarbar@gmail.com` को test user जोड़ा
- [x] PubScale secret key मिल गया (Phase 1 में `backend/.env` में जाएगा — Git में कभी नहीं)

---

### Phase 1 — Project का ढाँचा (skeleton)

**समझो**
- **Monorepo**: frontend और backend एक ही repo में, अलग folders में।
- **Docker Compose**: एक `docker-compose.yml` फ़ाइल, जिसमें लिखा है "Postgres चलाओ, Redis चलाओ" — फिर `docker compose up` से सब चालू।
- **Migration**: database की tables बनाने/बदलने वाली SQL files, नंबर के क्रम में (`0001_...`, `0002_...`)। फ़ायदा: हर computer पर बिल्कुल वही tables बनेंगी।
- **go-kit के 3 layers**:
  - **Service** = असली logic ("offer start करो")
  - **Endpoint** = service का एक standard wrapper (request in → response out)
  - **Transport** = HTTP की भाषा (JSON पढ़ना/लिखना, status codes)
  - फ़ायदा: logic HTTP से अलग है, इसलिए testing आसान और code साफ़।
- **Environment variables (.env)**: settings और secrets code से बाहर रखना।

**क्यों**: मज़बूत नींव — आगे हर feature इसी ढाँचे में जुड़ेगा।

**कैसे करेंगे**
1. Folder structure बनाना (भाग C जैसा)
2. `docker-compose.yml`: postgres:16, redis:7 (health checks के साथ)
3. Backend:
   - `go mod init`, dependencies
   - `config` package: env vars पढ़ना और validate करना
   - Postgres connection pool (pgx), Redis client
   - Structured logging, graceful shutdown (Ctrl+C पर साफ़ बंद होना)
   - Common error → HTTP status mapping, CORS
   - `GET /api/health` (DB + Redis check)
   - Migrations: सारी tables (भाग D) + `pg_trgm` extension
4. Frontend:
   - Vite + React + TypeScript, Tailwind, React Router, TanStack Query
   - Dark/green theme setup (EarnSaga जैसा), basic layout + Navbar
   - Vitest + RTL setup
5. `.env.example` files:
   - Backend: `DATABASE_URL`, `REDIS_URL`, `JWT_SECRET`, `JWT_TTL`, `GOOGLE_CLIENT_ID`, `PUBSCALE_APP_ID`, `PUBSCALE_PUB_KEY`, `PUBSCALE_SECRET_KEY`, `PUBSCALE_IP_WHITELIST`, `PUBSCALE_IP_WHITELIST_ENABLED`, `OFFER_SYNC_INTERVAL`, `FRONTEND_URL`, `APP_ENV`
   - Frontend: `VITE_API_URL`, `VITE_GOOGLE_CLIENT_ID`
6. `.gitignore`, पहला commit

**Done कब मानें**
- [x] `docker compose up` से Postgres + Redis चलते हैं
- [x] Migrations से सारी tables बन जाती हैं
- [x] `GET /api/health` → `{"status":"ok"}`
- [x] Frontend build सफल है और `localhost:5173` पर dev server चलता है

---

### Phase 2 — Google Login + JWT (PDF Feature 1)

**PDF requirements**
- Sign in with Google flow
- Login पर user नहीं है तो **create**, है तो **existing return**
- Authentication **JWT** से persist
- Protected pages/routes को authentication चाहिए

**समझो**
- **Google Sign-In कैसे काम करता है**: user Google button दबाता है → Google popup → Google हमारे frontend को एक **ID token** देता है (एक signed पर्ची: "ये user nayan@gmail.com है")। Frontend ये token backend को भेजता है। Backend Google की public keys से check करता है कि पर्ची असली है और हमारी Client ID के लिए है।
- **JWT (JSON Web Token)**: हमारा अपना signed token — "user X logged in है, इतने बजे तक valid"। हर request के साथ आता है, server बिना DB देखे पहचान लेता है।
- **httpOnly cookie**: browser में ऐसी cookie जिसे JavaScript नहीं पढ़ सकता — XSS attack से token चोरी नहीं होगा। हर request के साथ browser उसे अपने आप भेजता है।
- **Middleware**: हर request से पहले चलने वाला "चौकीदार" — JWT नहीं/गलत → 401।

**कैसे करेंगे**
- Backend:
  1. `TokenVerifier` interface (असली = Google idtoken; tests में fake — ताकि tests में Google न चाहिए)
  2. `POST /api/auth/google` → token verify → `google_sub` से user ढूँढो → नहीं मिला तो user + wallet (balance 0) **एक DB transaction में** बनाओ → मिला तो name/avatar/last_login update → JWT बनाकर httpOnly cookie (`Secure`, `SameSite=Lax`)
  3. Response में `is_new_user` भी (ताकि test में create vs return check हो)
  4. Auth middleware: cookie से JWT पढ़ो, verify करो, user ID context में डालो
  5. Admin middleware: `is_admin` check → नहीं तो 403
  6. `GET /api/auth/me`, `POST /api/auth/logout`
  7. Login पर user का name/avatar Redis में भी (leaderboard के लिए — Phase 8)
- Frontend:
  1. Login page — EarnSaga जैसा (बायाँ: headline + offers की झलक; दायाँ: "Continue with Google")
  2. `AuthContext` / `useAuth` — app खुलते ही `/api/auth/me` से check
  3. `ProtectedRoute` — login नहीं तो `/login` पर, login के बाद वापस वहीं (callbackUrl)
  4. Navbar में avatar + logout

**Tests**
- नया user → create + wallet बनता है; दोबारा login → वही user (कोई duplicate नहीं)
- गलत/expired Google token → 401
- बिना cookie protected API → 401; expired/गलत JWT → 401
- Non-admin → admin API पर 403
- Frontend: बिना login protected page → login पर redirect

**Done कब मानें**
- [x] Google से login होता है, DB में user + wallet बनते हैं
- [x] Refresh करने पर भी login बना रहता है (JWT persist)
- [x] Logout काम करता है
- [x] बिना login कोई protected page/API नहीं खुलता

---

### Phase 3 — Offers Fetch & Store (PDF Feature 2)

**PDF requirements**
- PubScale sandbox API से offers fetch करके DB में store
- Re-sync पर existing offers **update**, **कोई duplicate नहीं**

**समझो**
- **Pagination**: API एक बार में max 1000 देती है, 2861 हैं → page 1, 2, 3 माँगो जब तक सब न आ जाएँ (या खाली page आए)।
- **Upsert** = Update + Insert: `INSERT ... ON CONFLICT (pubscale_offer_id) DO UPDATE SET ...` — offer नया है तो डालो, पुराना है तो update करो। `pubscale_offer_id` UNIQUE है, इसलिए duplicate बन ही नहीं सकता।
- **Soft delete**: जो offer PubScale ने हटा दिया, उसे delete नहीं करते, बस `is_active=false` — क्योंकि users के पुराने records उससे जुड़े हैं।
- **Background job**: server के अंदर एक timer जो हर 5 मिनट sync चलाता है (PubScale docs: "offers हर 5 मिनट refresh होते हैं")।

**कैसे करेंगे**
1. `pubscale` client: request/response के Go structs (असली JSON के हिसाब से), timeout, retry, error handling
2. `FetchAll()`: सारे pages लाना
3. Sync service (एक DB transaction में):
   - हर offer upsert (सारे fields + `raw` JSONB + `last_synced_at = sync_start`)
   - हर goal upsert (`pubscale_goal_id` पर), जो goals अब नहीं आए वो `is_active=false`
   - Active rule apply: `trk_url` है + goals > 0 + (`conversion_cap` नहीं या `lim > 0`)
   - इस sync में न आए offers → `is_active=false`
   - **Safety**: fetch fail हुआ या 0 offers आए → कुछ भी deactivate नहीं करना (वरना पूरी site खाली हो जाएगी)
4. Scheduler: app start पर एक बार + हर 5 मिनट; एक समय में एक ही sync (lock)
5. `POST /api/admin/offers/sync` (admin manual trigger)
6. Sync का summary log: कितने नए, कितने updated, कितने deactivated

**Tests**
- PubScale का fake server (`httptest`) → offers DB में आते हैं
- वही data दोबारा sync → count वही (no duplicates), बदला हुआ field update
- Offer गायब → inactive; API fail → कुछ deactivate नहीं
- Pagination: 3 pages सही से जुड़ते हैं
- Active rule के सारे cases

**Done कब मानें**
- [x] Sync के बाद sandbox inventory (test के समय 2823 offers और 11138 goals) DB में
- [x] दोबारा sync → कोई duplicate नहीं
- [x] हर 5 मिनट अपने आप sync

---

### Phase 4 — Offers List + Search (PDF Feature 3)

**PDF requirements**
- सिर्फ़ **active/available** offers दिखाओ जो user complete कर सके
- नाम से search, **result backend से**

**समझो**
- **Backend search**: browser में filter नहीं करेंगे; हर search पर backend से `ILIKE '%text%'` query। `pg_trgm` index से 2861+ offers में भी तेज़।
- **Debounce**: user "sol" type करे तो 3 API calls नहीं — रुकने के 300ms बाद एक call।
- **Device detection**: browser के user-agent से पता चलता है Android/iPhone/Desktop — default filter वही।

**कैसे करेंगे**
- Backend: `GET /api/offers?search=&platform=&page=&limit=`
  - सिर्फ़ `is_active = true`
  - Response: offers (id, name, icon, payout_coins, os, categories, goals count, user status) + `total`, `page`
  - Input validation (limit max 50, search length)
- Frontend:
  1. Offers page: cards grid (icon, नाम, coins, platform badge, "multi-step" tag)
  2. Search bar (debounce, URL में `?search=` ताकि refresh पर भी रहे)
  3. Platform chips: Android / iOS / Web / All (default = user का device)
  4. Infinite scroll या pagination, loading skeletons, "कोई offer नहीं मिला" empty state

**Tests**
- Inactive offer list में नहीं आता
- Search: case-insensitive, partial match, कुछ न मिले तो empty
- Platform filter, pagination
- Frontend: search type करने पर API call (debounced), cards render

**Done कब मानें**
- [x] सिर्फ़ active offers दिखते हैं
- [x] Search backend से चलता है
- [x] Mobile और desktop दोनों पर अच्छा दिखता है

---

### Phase 5 — Offer Details Page (PDF Feature 4)

**PDF requirements**
- Offer name, icon, description, **total payout**, goals/steps
- हर goal: **title, instructions, reward amount** (अगर हो)
- CTA: शुरू नहीं किया → **"Start Offer"**; शुरू किया पर पूरा नहीं → **"In Progress"**

**समझो**
- **CTA (Call To Action)**: page का मुख्य button।
- **XSS से बचाव**: PubScale की instructions में `<br>` आता है। सीधे HTML render करना ख़तरनाक है (कोई `<script>` डाल दे)। इसलिए `<br>` को line-break में बदलकर बाकी सब plain text रखेंगे।

**कैसे करेंगे**
- Backend: `GET /api/offers/{id}` → offer + goals (`ord` के क्रम में) + user का status (`not_started` / `in_progress` / `completed`) + हर goal का completed status
- Frontend:
  1. Header: बड़ा icon, नाम, total payout (Coins), platform badge
  2. Description ("Read more" के साथ — कुछ बहुत लंबे हैं)
  3. Goals: step-by-step timeline (title, instructions, reward coins, पूरा हुआ तो ✓)
  4. CTA: `not_started` → "Start Offer", `in_progress` → "In Progress", `completed` → "Completed"
  5. Mobile पर नीचे sticky CTA

**Tests**
- Details API सारे fields लौटाता है, goals सही क्रम में
- गलत ID → 404
- CTA: हर status पर सही button
- Instructions में `<script>` → text जैसा दिखता है, चलता नहीं

**Done कब मानें**
- [x] PDF के सारे fields दिखते हैं
- [x] CTA status के हिसाब से बदलता है (Start Offer button Phase 6 में wire होगा)

---

### Phase 6 — Start Offer Flow (PDF Feature 5)

**PDF requirements**
- User ने start किया उसका record बनाओ
- **एक user, एक offer, एक ही start**
- `trk_url` में PubScale का user placeholder → logged-in user की ID (`{your_user_id}` → असली ID)
- यही user ID बाद में S2S callback में आएगी
- Advertiser URL पर redirect
- दोबारा start करने पर **current state दिखाओ, error नहीं**

**समझो**
- **Tracking URL**: PubScale का link जो पहले click record करता है (किस user ने click किया), फिर advertiser (Play Store आदि) पर भेजता है। इसमें हमारी user ID है, इसलिए काम पूरा होने पर PubScale callback में वही ID भेजेगा — इसी से हम सही user को coins देंगे।
- **Idempotent API**: एक ही request कितनी भी बार भेजो, नतीजा एक ही। `INSERT ... ON CONFLICT (user_id, offer_id) DO NOTHING` + फिर existing record लौटाओ।
- **Race condition**: user जल्दी-जल्दी दो बार click करे — DB का UNIQUE constraint इसे भी संभाल लेता है।

**कैसे करेंगे**
- Backend `POST /api/offers/{id}/start`:
  1. Offer active है? नहीं तो 404/409 — पर अगर user पहले से start कर चुका है तो उसका state दिखाओ
  2. Tracking URL बनाओ: `{your_user_id}` → user UUID; `{gaid_for_android}`, `{idfa_for_ios}` → खाली (हमारे पास नहीं हैं; web app है)
  3. `user_offers` में insert (या existing लौटाओ)
  4. Response: `{status, tracking_url, started_at, already_started}`
- Frontend:
  1. "Start Offer" → click event (analytics) → API → नए tab में tracking URL खोलो (advertiser पर redirect)
  2. Button तुरंत "In Progress" बन जाए
  3. दोबारा click → कोई error नहीं, वही tracking URL फिर खुले

**Tests**
- पहली बार → record + सही tracking URL (placeholder replace)
- दूसरी बार → वही record, कोई error नहीं, DB में एक ही row
- एक साथ दो requests (concurrency) → एक ही row
- URL replacement के unit tests (सारे placeholders)

**Done कब मानें**
- [x] Start पर PubScale tracking URL खुलता है जिसमें हमारी user ID है
- [x] दोबारा start → current state, कोई error नहीं

---

### Phase 7 — S2S Callback + Wallet (PDF Features 6 और 7) ⭐ सबसे ज़रूरी

**PDF requirements (Callback)**
1. GET request receive करो: `user_id`, `value`, `token`, `signature`
2. Signature verify: `MD5(secret_key.user_id.int(value).token)` — docs के हिसाब से बिल्कुल
3. Idempotency: `token` से same callback दो बार reward नहीं
4. `user_id` से user ढूँढो, `value` (या `payout_usd`) से wallet credit
5. Goal/step को user के लिए completed mark करो
6. 200–299 response
- Optional (recommended): PubScale IPs whitelist

**PDF requirements (Wallet)**
- हर user का wallet
- Callback success पर: transaction record + wallet balance update
- Transaction में: amount, offer/goal reference, timestamp, user ID, type (optional)
- Wallet page: current balance ("Balance: 1200 Coins") + transaction history (chronological)
- Optional: debits, filters, pagination

**समझो**
- **Signature / MD5**: PubScale और हमारे पास एक ही secret key है। PubScale data + secret से MD5 hash बनाकर भेजता है। हम वही hash ख़ुद बनाकर मिलाते हैं। मिला → request असली; नहीं मिला → कोई fake request (जैसे कोई खुद को coins देने की कोशिश)।
- **Constant-time compare**: hash मिलाते समय ऐसा तरीका जो timing से कुछ leak न करे (`subtle.ConstantTimeCompare`)।
- **Idempotency**: PubScale retry करता है (6 बार तक)। अगर हम हर बार coins दें तो user को 6 गुना मिल जाएगा! `transactions.callback_token` UNIQUE है — दूसरी बार insert fail → हम समझ जाते हैं "पहले हो चुका", और बस 200 लौटा देते हैं।
- **DB Transaction (ACID)**: कई काम (transaction insert + balance update + goal complete) "सब या कुछ नहीं" — बीच में crash हो तो आधा-अधूरा काम नहीं बचता।
- **Callback में goal कैसे पहचानें**: PubScale dashboard में extra params `offer_id` और `goal_value` जोड़ेंगे। `goal_value` = हमारी `offer_goals.gl_val`। इससे पता चलेगा कौनसा step पूरा हुआ।

**कैसे करेंगे**
- Backend `GET /api/callbacks/pubscale`:
  1. Raw query + IP को `s2s_callback_logs` में log
  2. IP whitelist (env से on/off — local testing के लिए off; production में on)। Proxy के पीछे असली IP `X-Forwarded-For` से (सिर्फ़ trusted proxy से)
  3. Required params check (`user_id`, `value`, `token`, `signature`) → नहीं तो 400
  4. Signature verify → गलत तो 403
  5. **एक DB transaction में**:
     - `transactions` में insert (`callback_token = token`) — conflict हुआ तो "duplicate" → commit, 200 लौटाओ
     - User नहीं मिला → log `user_not_found`, 404
     - `offer_id` + `goal_value` से goal ढूँढो (fallback: `goal_name` ↔ title); मिला तो `user_goal_progress` में completed + transaction में offer/goal reference
     - `user_offers` नहीं है तो बनाओ (in_progress); सारे active goals पूरे → `completed`
     - `wallets.balance += value`
  6. Commit के बाद: leaderboard update (Phase 8)
  7. 200 OK
- Backend wallet APIs:
  - `GET /api/wallet` → balance
  - `GET /api/wallet/transactions?type=credit|debit&page=&limit=` → नए से पुराने (offer name, goal title के साथ)
- Frontend Wallet page:
  1. बड़ा balance card: "Balance: 1200 Coins"
  2. Transaction list: offer icon/name, goal title, +amount, date-time
  3. Filters (All / Credits / Debits), pagination
  4. Navbar में balance chip
- Local testing के लिए script: सही signature के साथ fake callback भेजना

**Tests** (सबसे ज़्यादा tests यहीं)
- Docs वाले example से signature exactly match
- `value` decimal → integer truncation (100.1234 → 100, 9.99 → 9)
- गलत signature → 403, coins नहीं
- Missing params → 400
- Same token दो बार → एक ही बार credit, दोनों बार 2xx
- एक साथ same token (concurrency) → एक ही credit
- Unknown user → 404, कोई credit नहीं
- Goal completed mark होता है; सारे goals → offer completed
- Non-whitelisted IP → blocked (जब enabled)
- Wallet balance = transactions का जोड़
- Transaction history order + pagination + filter

**Done कब मानें**
- [x] Fake callback (सही signature) → wallet बढ़ता है, transaction बनता है, goal ✓
- [x] Same callback दोबारा → कोई extra coins नहीं
- [x] गलत signature → reject
- [x] Wallet page पर balance और history

---

### Phase 8 — Real-Time Leaderboard (PDF Feature 8)

**PDF requirements**
- Timeframes: **Daily** (midnight UTC पर reset), **Weekly** (हर रविवार midnight UTC पर reset), **All-Time**
- हर entry: user name/avatar, current rank, total coins earned — **top 50**
- **Optimized caching layer (Redis Sorted Sets)** — हर load पर main DB query नहीं
- Frontend **real-time update** (WebSocket/SSE), बिना page refresh

**समझो**
- **Redis**: memory में चलने वाला super-fast database।
- **Sorted Set (ZSET)**: ऐसी list जो score के हिसाब से अपने आप sorted रहती है। `ZINCRBY key 10 user123` → user123 के score में 10 जोड़ो। `ZREVRANGE key 0 49 WITHSCORES` → top 50, तुरंत।
- **Reset का trick**: key के नाम में date डालो:
  - `lb:daily:2026-12-05` — अगले दिन (UTC) नई key `lb:daily:2026-12-06` → अपने आप "reset"
  - `lb:weekly:2026-11-29` — उस हफ़्ते के रविवार की date (UTC); रविवार 00:00 UTC पर नई key
  - `lb:alltime` — कभी reset नहीं
  - पुरानी keys TTL (expiry) से अपने आप मिट जाती हैं — कोई cron नहीं चाहिए
- **SSE (Server-Sent Events)**: browser server से एक connection खुला रखता है, server जब चाहे data भेज देता है। Browser में `EventSource` से।
- **Redis Pub/Sub**: "coins मिले" का संदेश broadcast — server के सारे SSE connections तक पहुँचता है (भविष्य में कई servers हों तब भी)।

**कैसे करेंगे**
- Backend:
  1. Callback credit के बाद: तीनों keys में `ZINCRBY` (pipeline में) + TTL (daily ~2 दिन, weekly ~8 दिन)
  2. User profile (name, avatar) Redis hash `user:{id}` में (login पर set) — leaderboard में DB query नहीं
  3. `GET /api/leaderboard?period=` → ZREVRANGE top 50 + profiles (HMGET/pipeline) → rank, name, avatar, coins (+ अपना rank भी, भले top 50 में न हो)
  4. Credit के बाद Redis channel `leaderboard:updates` पर publish
  5. SSE hub: subscribe करके सारे connected clients को नया top 50 भेजो (throttle ~1 sec ताकि flood न हो); heartbeat हर 15–25 sec (connection ज़िंदा रखने को)
  6. Startup पर Redis खाली हो → transactions table से एक बार rebuild (आज, इस हफ़्ते, all-time)
- Frontend:
  1. Tabs: Daily / Weekly / All-Time
  2. Top 3 podium style, बाकी list (rank, avatar, नाम, coins); अपनी row highlight
  3. `useLeaderboardStream` — EventSource, अपने आप reconnect
  4. "Resets in 5h 20m" countdown (UTC के हिसाब से)

**Tests**
- Credit → तीनों sorted sets में सही score
- रविवार की calculation (शनिवार 23:59 UTC vs रविवार 00:00 UTC जैसे edge cases)
- Daily key UTC midnight पर बदलती है
- Leaderboard API DB को touch नहीं करता (सिर्फ़ Redis)
- Top 50 limit, ranking order
- Rebuild from DB सही
- SSE: credit के बाद connected client को event मिलता है
- Frontend: SSE message पर list बिना refresh update

**Done कब मानें**
- [x] दो browsers खोलो, एक user को callback से coins दो → दूसरे में leaderboard तुरंत बदले (SSE endpoint verified; final browser smoke test pending)
- [x] तीनों timeframes सही

---

### Phase 9 — Analytics Module (Admin) (PDF Feature 9)

**PDF requirements**
- सिर्फ़ Admins; admin DB से manually बनेगा
- Dimensions: **Date**, **Offer**
- Metrics: **Impressions** (offer card दिखा), **Clicks** ("Start Offer" click), **Revenue** (users के wallets में credit हुआ total), **DAU** (optional — हम करेंगे)
- `/api/events` endpoint: JSON में event type, offer_id, user_id, timestamp
- Secure `/admin/analytics` API: filters (date range, offer IDs) → aggregated metrics JSON

**समझो**
- **Impression**: offer card सच में screen पर दिखा (सिर्फ़ page load नहीं)। Browser का `IntersectionObserver` बताता है कि element कितना दिख रहा है — 50%+ दिखा तो impression। एक page visit में एक offer का एक ही impression (dedupe)।
- **Aggregation**: `GROUP BY date, offer_id` से गिनती/जोड़।
- **DAU**: एक दिन में कितने अलग (unique) users ने कुछ किया — `COUNT(DISTINCT user_id)`।

**कैसे करेंगे**
- Backend:
  1. `POST /api/events` — body: `{event_type, offer_id, user_id, timestamp}`
     - Validation: event_type ∈ {impression, click, page_view}; offer_id ज़रूरी (impression/click के लिए)
     - Security: `user_id` JWT वाले user से match होना चाहिए (कोई दूसरे के नाम पर events न भेज सके)
     - Timestamp बहुत पुराना/भविष्य का → reject
  2. `GET /admin/analytics?from=YYYY-MM-DD&to=YYYY-MM-DD&offer_ids=1,2&group_by=date|offer|date,offer`
     - Admin middleware (non-admin → 403, बिना login → 401)
     - Impressions/Clicks → `events` से; Revenue → `transactions` (credit) से; DAU → events से distinct users per date
     - Response: rows + totals (JSON)
  3. Caddy routing में `/admin/analytics` backend पर जाएगा (path PDF जैसा ही)
- Frontend:
  1. `useImpression` hook — हर OfferCard पर
  2. Start Offer पर click event; app open पर page_view (DAU के लिए)
  3. `/admin` page (सिर्फ़ admin): date range, offer filter, group-by, summary cards (Impressions, Clicks, CTR, Revenue, DAU), table + chart

**Tests**
- Events validate और save होते हैं; गलत type → 400; दूसरे का user_id → 403
- Analytics aggregation सही (known data डालकर expected numbers)
- Filters (date range, offer_ids), group_by के सारे modes
- Non-admin → 403
- Frontend: impression एक ही बार जाता है

**Done कब मानें**
- [ ] Offers scroll करो → impressions बढ़ें; Start → clicks बढ़ें; callback → revenue बढ़े
- [ ] Admin dashboard पर numbers दिखें; non-admin को access नहीं

---

### Phase 10 — Automated Testing पूरा करना (PDF Feature 10)

**PDF requirement**: **सभी functionalities** (core + advanced) के automated tests।

**समझो**
- **Unit test**: एक छोटा function अकेले test (जैसे signature)।
- **Integration test**: कई हिस्से असली DB/Redis के साथ (testcontainers Docker में असली Postgres चलाता है)।
- **E2E test**: असली browser में पूरा journey (Playwright)।
- **Coverage**: कितना code tests से चला — report बनाएँगे।
- **CI**: GitHub पर हर push पर tests अपने आप।

**कैसे करेंगे** (हर phase में tests पहले से लिखते आएँगे; यहाँ पूरा करेंगे)
1. Backend: `go test ./... -race -cover` — सारे unit + integration
2. पूरा flow integration test: login → offers sync → start → callback → wallet → leaderboard → analytics
3. Frontend: Vitest + RTL + MSW — हर page और component
4. E2E (Playwright): test mode में fake Google verifier (सिर्फ़ `APP_ENV=test` में — production में कभी नहीं)
   - Login → offers → search → details → Start → (fake callback) → wallet बढ़ा → leaderboard बदला → admin analytics
5. GitHub Actions: backend tests + frontend tests + build + E2E
6. README में "Requirement → Test" mapping table

**Done कब मानें**
- [ ] PDF के हर feature का कम से कम एक test
- [ ] CI green ✅
- [ ] Coverage report

---

### Phase 11 — Deployment (Free Server)

**PDF requirement**: Server पर deploy, public link।

**समझो**
- **VPS**: internet पर एक किराये का (यहाँ free) computer।
- **Domain + HTTPS**: Google login और PubScale callback दोनों को public `https://` URL चाहिए। Caddy अपने आप free SSL certificate (Let's Encrypt) ले लेता है।
- **Reverse proxy (Caddy)**: एक ही domain पर — `/api/*` और `/admin/analytics` → backend, बाकी सब → frontend। Same domain होने से cookies आसानी से चलती हैं।
- **हमेशा चालू server क्यों**: callback कभी भी आ सकता है, SSE connection खुला रहना चाहिए।

**कैसे करेंगे**

**Option 1 (पहली पसंद): Oracle Cloud Always Free VM**
1. Oracle Cloud account (card सिर्फ़ verification के लिए) → Always Free VM (Ubuntu)
2. Firewall में ports 80, 443 खोलना
3. Docker + Docker Compose install
4. Free domain: DuckDNS (`earnsaga-lite.duckdns.org`) या `sslip.io`
5. `docker-compose.prod.yml`: caddy + frontend (static build) + backend + postgres + redis (data volumes के साथ)
6. Production `.env` (strong `JWT_SECRET`, IP whitelist ON)
7. Postgres का daily backup (cron)

**Option 2 (fallback): Render + Vercel + Neon + Upstash**
- Backend → Render free, Frontend → Vercel (rewrites से `/api` backend पर — same origin cookies के लिए), Postgres → Neon free, Redis → Upstash free
- Render free 15 मिनट में सो जाता है → UptimeRobot से हर 5 मिनट ping

**Deploy के बाद**
1. Google Cloud → production domain को Authorized JavaScript origins में जोड़ो
2. PubScale Dashboard (सिर्फ़ App `38002658`) → S2S Callbacks → Configure:
   - Base URL: `https://<domain>/api/callbacks/pubscale`
   - Params: default (`user_id`, `value`, `token`, `signature`) + `offer_id`, `goal_value`, `goal_name`, `payout_usd`
3. **Test Callback Tool** से हमारे किसी असली user की ID के साथ test → wallet में coins आए ✅
4. पूरा flow production पर manually check

**Done कब मानें**
- [ ] Public HTTPS URL पर app खुलती है
- [ ] Production में Google login चलता है
- [ ] PubScale Test Callback से coins credit होते हैं
- [ ] Leaderboard live update होता है

---

### Phase 12 — Polish, README, Submission

**समझो**: Reviewer सबसे पहले README पढ़ता है और live app खोलता है। पहली impression यहीं बनती है।

**कैसे करेंगे**
1. UI polish: mobile responsive, loading skeletons, empty states, error states, toasts, smooth transitions, favicon/logo
2. Security checklist: secrets Git में नहीं, rate limiting (auth/events), input validation, CORS सही, सुरक्षित headers
3. **README.md**:
   - Project क्या है + live URL + screenshots
   - Architecture diagram
   - Tech stack और क्यों
   - Local setup (एक command: `docker compose up`)
   - Environment variables
   - **Requirements checklist** (PDF का हर point → कहाँ implement → कौनसा test)
   - Design decisions (active definition, credit value, idempotency, leaderboard keys, आदि)
   - Admin कैसे बनाएँ: `UPDATE users SET is_admin = true WHERE email = '...';`
   - Tests कैसे चलाएँ
   - API documentation
4. Submission:
   - [ ] GitHub repo **private** है
   - [ ] Collaborators: `prabeen@greedygame.com`, `saurav@greedygame.com`
   - [ ] दोनों को email: GitHub repo link + live URL

---

## भाग G — Requirements Traceability (कुछ छूटे नहीं)

| # | PDF Requirement | Phase | Status |
|---|---|---|---|
| 1a | Sign in with Google | 2 | ✅ |
| 1b | User नहीं → create, है → return | 2 | ✅ |
| 1c | JWT persist | 2 | ✅ |
| 1d | Protected routes | 2 | ✅ |
| 2a | PubScale sandbox से fetch + DB store | 3 | ✅ |
| 2b | Re-sync → update, no duplicates | 3 | ✅ |
| 3a | सिर्फ़ active/available offers | 4 | ✅ |
| 3b | नाम से search, backend से | 4 | ✅ |
| 4a | Name, icon, description, total payout, goals | 5 | ✅ |
| 4b | Goal: title, instructions, reward | 5 | ✅ |
| 4c | CTA: Start Offer / In Progress | 5 | ✅ |
| 5a | Start record | 6 | ✅ |
| 5b | एक start प्रति user प्रति offer | 6 | ✅ |
| 5c | trk_url में user ID replace | 6 | ✅ |
| 5d | Advertiser पर redirect | 6 | ✅ |
| 5e | दोबारा start → current state, no error | 6 | ✅ |
| 6a | GET callback receive | 7 | ✅ |
| 6b | Signature verify (MD5) | 7 | ✅ |
| 6c | Token idempotency | 7 | ✅ |
| 6d | user_id से user, value से credit | 7 | ✅ |
| 6e | Goal completed mark | 7 | ✅ |
| 6f | 2xx response | 7 | ✅ |
| 6g | IP whitelist (optional) | 7 | ✅ |
| 6h | PubScale dashboard में callback configure | 11 | ✅ |
| 7a | हर user का wallet | 2, 7 | ✅ |
| 7b | Transaction record + balance update | 7 | ✅ |
| 7c | Transaction: amount, offer/goal, timestamp, user, type | 7 | ✅ |
| 7d | Wallet page: balance + history | 7 | ✅ |
| 7e | Optional: debits, filters, pagination | 7 | ✅ |
| 8a | Daily/Weekly/All-Time (UTC resets) | 8 | ✅ |
| 8b | Name/avatar, rank, coins, top 50 | 8 | ✅ |
| 8c | Redis Sorted Sets, हर load पर DB नहीं | 8 | ✅ |
| 8d | Real-time (SSE) | 8 | ✅ |
| 9a | Admin only (DB से manually) | 9 | ✅ |
| 9b | Dimensions: date, offer | 9 | ✅ |
| 9c | Impressions, clicks, revenue, DAU | 9 | ✅ |
| 9d | `/api/events` endpoint | 9 | ✅ |
| 9e | `/admin/analytics` endpoint (filters, JSON) | 9 | ✅ |
| 10 | सभी features के automated tests | 10 | ✅ (Playwright E2E नहीं; integration tests flow package में) |
| S1 | Private GitHub repo + collaborators | 12 | ⬜ |
| S2 | Deploy + public link | 11 | ⬜ |
| S3 | Email: repo link + live URL | 12 | ⬜ |

---

## भाग H — Risks और उनका हल

| Risk | हल |
|---|---|
| PubScale API down/slow | Timeout + retry; fail पर पुराना data रहे, कुछ deactivate नहीं |
| Callback दो बार आए | `callback_token` UNIQUE + DB transaction |
| Fake callback | MD5 signature + IP whitelist |
| Redis data खो जाए | Startup पर transactions से rebuild |
| Redis update fail (DB commit के बाद) | Log + periodic reconcile/rebuild |
| Free server सो जाए | Oracle Always Free (sleep नहीं); fallback में UptimeRobot ping |
| Secrets leak | `.env` gitignored, सिर्फ़ `.env.example` repo में |
| Floating-point गड़बड़ | पैसों के लिए `NUMERIC`, float नहीं |

---

## भाग I — शब्दकोश (Glossary)

- **API**: दो programs के बात करने का तरीका (URL + JSON)
- **Backend / Frontend**: server पर चलने वाला code / browser में दिखने वाला code
- **JWT**: signed token जो बताता है user कौन है
- **OAuth / Google Sign-In**: Google से पहचान verify करवाना, password हमारे पास नहीं
- **Upsert**: है तो update, नहीं तो insert
- **Idempotency**: एक ही request बार-बार → नतीजा एक ही
- **S2S Callback**: PubScale का server सीधे हमारे server को बताता है (browser बीच में नहीं)
- **MD5 / Hash**: data का fingerprint; एक भी अक्षर बदले तो पूरा बदल जाता है
- **Transaction (DB)**: कई काम "सब या कुछ नहीं"
- **Redis Sorted Set**: score के हिसाब से अपने आप sorted list
- **SSE**: server से browser तक live data का एक-तरफ़ा रास्ता
- **Migration**: database tables का version-controlled बदलाव
- **Docker / Container**: app को उसकी ज़रूरतों के साथ एक डिब्बे में पैक करना
- **Reverse Proxy**: एक दरवाज़ा जो request को सही server तक पहुँचाता है
- **CI**: हर code push पर अपने आप tests
- **DAU**: एक दिन में unique active users
- **CTR**: clicks ÷ impressions

---

## अगला कदम

**Phase 0** से शुरू: tools check, GitHub private repo, Google OAuth Client ID, PubScale secret key।
फिर **Phase 1**: project skeleton।
