import { useEffect, useState } from 'react'
import { GoogleLogin } from '@react-oauth/google'

type ServiceStatus = 'checking' | 'online' | 'offline'

type HealthResponse = {
  status: string
  dependencies?: {
    postgres: string
    redis: string
  }
}

type User = {
  id: string
  email: string
  name: string
  avatar_url: string
  is_admin: boolean
}

type Platform = 'all' | 'android' | 'ios' | 'web'

type Offer = {
  id: number
  name: string
  description: string
  icon_url: string
  offer_type: string
  os: string
  payout_coins: number
  goal_count: number
  status?: 'in_progress' | 'completed'
}

type OffersResponse = {
  offers: Offer[]
  total: number
  page: number
  limit: number
}

const apiURL = import.meta.env.VITE_API_URL ?? 'http://localhost:8080'

function App() {
  const [user, setUser] = useState<User | null>(null)
  const [authChecking, setAuthChecking] = useState(true)
  const [authError, setAuthError] = useState('')
  const [backendStatus, setBackendStatus] = useState<ServiceStatus>('checking')
  const [health, setHealth] = useState<HealthResponse | null>(null)
  const [offers, setOffers] = useState<Offer[]>([])
  const [offersTotal, setOffersTotal] = useState(0)
  const [offersLoading, setOffersLoading] = useState(false)
  const [offersError, setOffersError] = useState('')
  const [query, setQuery] = useState('')
  const [search, setSearch] = useState('')
  const [platform, setPlatform] = useState<Platform>(detectPlatform())
  const [page, setPage] = useState(1)

  useEffect(() => {
    fetch(`${apiURL}/api/auth/me`, { credentials: 'include' })
      .then(async (response) => {
        if (response.ok) {
          const data = (await response.json()) as { user: User }
          setUser(data.user)
        }
      })
      .catch(() => undefined)
      .finally(() => setAuthChecking(false))
  }, [])

  useEffect(() => {
    if (!user) {
      return
    }
    fetch(`${apiURL}/api/health`)
      .then(async (response) => {
        const data = (await response.json()) as HealthResponse
        setHealth(data)
        setBackendStatus(response.ok ? 'online' : 'offline')
      })
      .catch(() => setBackendStatus('offline'))
  }, [user])

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setSearch(query.trim())
      setPage(1)
    }, 300)
    return () => window.clearTimeout(timer)
  }, [query])

  useEffect(() => {
    if (!user) {
      return
    }
    const controller = new AbortController()
    const params = new URLSearchParams({
      search,
      platform,
      page: String(page),
      limit: '12',
    })
    setOffersLoading(true)
    setOffersError('')
    fetch(`${apiURL}/api/offers?${params.toString()}`, {
      credentials: 'include',
      signal: controller.signal,
    })
      .then(async (response) => {
        if (response.status === 401) {
          setUser(null)
          return null
        }
        if (!response.ok) {
          throw new Error('Unable to load offers.')
        }
        return (await response.json()) as OffersResponse
      })
      .then((data) => {
        if (data) {
          setOffers(data.offers)
          setOffersTotal(data.total)
        }
      })
      .catch((error: unknown) => {
        if (error instanceof DOMException && error.name === 'AbortError') {
          return
        }
        setOffersError(error instanceof Error ? error.message : 'Unable to load offers.')
      })
      .finally(() => setOffersLoading(false))

    return () => controller.abort()
  }, [user, search, platform, page])

  async function handleGoogleSuccess(credential: string | undefined) {
    if (!credential) {
      setAuthError('Google did not return a sign-in credential.')
      return
    }

    setAuthError('')
    try {
      const response = await fetch(`${apiURL}/api/auth/google`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'include',
        body: JSON.stringify({ credential }),
      })
      if (!response.ok) {
        throw new Error('Google authentication failed.')
      }
      const data = (await response.json()) as { user: User }
      setUser(data.user)
    } catch (error) {
      setAuthError(error instanceof Error ? error.message : 'Unable to sign in.')
    }
  }

  async function handleLogout() {
    await fetch(`${apiURL}/api/auth/logout`, {
      method: 'POST',
      credentials: 'include',
    })
    setUser(null)
  }

  if (authChecking) {
    return <div className="loading-screen">Checking your session…</div>
  }

  if (!user) {
    return (
      <main className="login-shell">
        <div className="login-brand">
          <span className="brand-mark">E</span>
          <span>EarnSaga <em>Lite</em></span>
        </div>
        <section className="login-content">
          <div className="login-intro">
            <p className="eyebrow">Play. Complete. Earn.</p>
            <h1>Get rewarded for the things you already enjoy.</h1>
            <p className="hero-text">
              Complete apps, games, and tasks from trusted partners. Your
              rewards journey starts with one secure sign-in.
            </p>
          </div>
          <div className="login-card">
            <p className="eyebrow">Welcome to EarnSaga</p>
            <h2>Sign in to earn</h2>
            <p>Unlock offers, track your rewards, and build your wallet.</p>
            <div className="google-button">
              <GoogleLogin
                onSuccess={(response) => void handleGoogleSuccess(response.credential)}
                onError={() => setAuthError('Google sign-in was cancelled or failed.')}
                useOneTap={false}
                theme="filled_black"
                shape="rectangular"
                text="continue_with"
                width="320"
              />
            </div>
            {authError && <p className="auth-error" role="alert">{authError}</p>}
            <small>We never post to your account or share your data.</small>
          </div>
        </section>
      </main>
    )
  }

  const totalPages = Math.max(1, Math.ceil(offersTotal / 12))

  return (
    <main className="app-shell">
      <nav className="topbar">
        <a className="brand" href="/" aria-label="EarnSaga Lite home">
          <span className="brand-mark">E</span>
          <span>EarnSaga <em>Lite</em></span>
        </a>
        <div className="account-actions">
          <span className="user-name">{user.name}</span>
          <button className="logout-button" type="button" onClick={() => void handleLogout()}>
            Sign out
          </button>
        </div>
      </nav>

      <section className="dashboard-heading">
        <div>
          <p className="eyebrow">Welcome back, {user.name.split(' ')[0]}.</p>
          <h1>Find your next reward.</h1>
          <p className="hero-text">Choose an offer, complete the steps, and earn coins.</p>
        </div>
        <div className="compact-status">
          <span className={`status-dot ${backendStatus}`} />
          <span>{backendStatus === 'online' ? 'All systems operational' : 'Checking systems…'}</span>
        </div>
      </section>

      <section className="offers-section" aria-labelledby="offers-heading">
        <div className="offers-toolbar">
          <div>
            <p className="eyebrow">Curated for you</p>
            <h2 id="offers-heading">Available offers</h2>
          </div>
          <span className="offer-count">{offersTotal.toLocaleString()} offers</span>
        </div>

        <div className="offer-controls">
          <label className="search-field">
            <span className="sr-only">Search offers by name</span>
            <span className="search-icon">⌕</span>
            <input
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              placeholder="Search offers by name"
              type="search"
            />
          </label>
          <div className="platform-chips" aria-label="Filter offers by platform">
            {(['all', 'android', 'ios', 'web'] as Platform[]).map((value) => (
              <button
                className={platform === value ? 'platform-chip active' : 'platform-chip'}
                key={value}
                type="button"
                onClick={() => {
                  setPlatform(value)
                  setPage(1)
                }}
              >
                {value === 'all' ? 'All' : value === 'ios' ? 'iOS' : value[0].toUpperCase() + value.slice(1)}
              </button>
            ))}
          </div>
        </div>

        {offersLoading && <OfferGridSkeleton />}
        {!offersLoading && offersError && <p className="state-message error-state">{offersError}</p>}
        {!offersLoading && !offersError && offers.length === 0 && (
          <p className="state-message">No offers found. Try a different search or platform.</p>
        )}
        {!offersLoading && !offersError && offers.length > 0 && (
          <div className="offer-grid">
            {offers.map((offer) => <OfferCard key={offer.id} offer={offer} />)}
          </div>
        )}

        {totalPages > 1 && (
          <div className="pagination">
            <button type="button" disabled={page === 1} onClick={() => setPage((current) => current - 1)}>
              Previous
            </button>
            <span>Page {page} of {totalPages}</span>
            <button type="button" disabled={page === totalPages} onClick={() => setPage((current) => current + 1)}>
              Next
            </button>
          </div>
        )}
      </section>

      <footer>
        <span>EarnSaga Lite</span>
        <span>Signed in as {user.email}</span>
      </footer>
    </main>
  )
}

function ServiceRow({ label, status }: { label: string; status: ServiceStatus }) {
  const labelForStatus = status === 'online' ? 'Online' : status === 'checking' ? 'Checking' : 'Offline'
  return (
    <div className="service-row">
      <span>{label}</span>
      <span className={`service-status ${status}`}>
        <span className="status-dot" />
        {labelForStatus}
      </span>
    </div>
  )
}

function detectPlatform(): Platform {
  if (typeof navigator === 'undefined') {
    return 'web'
  }
  if (/android/i.test(navigator.userAgent)) {
    return 'android'
  }
  if (/iphone|ipad|ipod/i.test(navigator.userAgent)) {
    return 'ios'
  }
  return 'web'
}

function OfferCard({ offer }: { offer: Offer }) {
  const payout = offer.payout_coins.toLocaleString(undefined, {
    maximumFractionDigits: 2,
  })
  return (
    <article className="offer-card">
      <div className="offer-card-top">
        <div className="offer-icon">
          {offer.icon_url ? <img src={offer.icon_url} alt="" /> : <span>{offer.name.charAt(0)}</span>}
        </div>
        <span className="platform-badge">{offer.os}</span>
      </div>
      <h3>{offer.name}</h3>
      <p className="offer-description">{offer.description || 'Complete this offer to earn rewards.'}</p>
      <div className="offer-card-bottom">
        <div>
          <span className="reward-label">Earn up to</span>
          <strong>{payout} <small>Coins</small></strong>
        </div>
        <span className="goal-count">{offer.goal_count} {offer.goal_count === 1 ? 'step' : 'steps'}</span>
      </div>
      {offer.status === 'in_progress' && <span className="progress-label">In progress</span>}
    </article>
  )
}

function OfferGridSkeleton() {
  return (
    <div className="offer-grid" aria-label="Loading offers">
      {Array.from({ length: 6 }, (_, index) => <div className="offer-skeleton" key={index} />)}
    </div>
  )
}

export default App
