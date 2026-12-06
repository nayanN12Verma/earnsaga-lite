import { useCallback, useEffect, useRef, useState } from 'react'
import { GoogleLogin } from '@react-oauth/google'
import { AdminAnalyticsPage } from './AdminAnalyticsPage'
import { OfferDetailPage } from './OfferDetailPage'
import { LeaderboardPage } from './LeaderboardPage'
import { WalletPage } from './WalletPage'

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
  is_sandbox?: boolean
  status?: 'in_progress' | 'completed'
}

type OffersResponse = {
  offers: Offer[]
  total: number
  page: number
  limit: number
}

type PreferenceStatus = 'pending' | 'completed' | 'skipped'

type OnboardingDraft = {
  step: 1 | 2 | 3
  gender: string
  age_group: string
  device: string
}

type SurveyDraft = {
  step: 1 | 2 | 3
  incent_experience: string
  vpn_usage: string
  join_reason: string
}

const apiURL = import.meta.env.VITE_API_URL ?? 'http://localhost:8080'

// Tiny hash router: "#/offers/42" opens offer 42, anything else is the offers list.
// Hash routes survive page refresh and work with the browser Back button.
function parseOfferId(hash: string): number | null {
  const match = /^#\/offers\/(\d+)$/.exec(hash)
  return match ? Number(match[1]) : null
}

function isWalletRoute(hash: string): boolean {
  return hash === '#/wallet'
}

function isLeaderboardRoute(hash: string): boolean {
  return hash === '#/leaderboard'
}

function isAdminRoute(hash: string): boolean {
  return hash === '#/admin'
}

async function sendAnalyticsEvent(
  apiURL: string,
  userID: string,
  eventType: 'impression' | 'click' | 'page_view',
  offerID: number | null,
) {
  await fetch(`${apiURL}/api/events`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    credentials: 'include',
    body: JSON.stringify({
      event_type: eventType,
      offer_id: offerID,
      user_id: userID,
      timestamp: new Date().toISOString(),
    }),
  }).catch(() => undefined)
}

function App() {
  const [user, setUser] = useState<User | null>(null)
  const [offerId, setOfferId] = useState<number | null>(() => parseOfferId(window.location.hash))
  const [walletRoute, setWalletRoute] = useState(() => isWalletRoute(window.location.hash))
  const [leaderboardRoute, setLeaderboardRoute] = useState(() => isLeaderboardRoute(window.location.hash))
  const [adminRoute, setAdminRoute] = useState(() => isAdminRoute(window.location.hash))
  const [walletBalance, setWalletBalance] = useState<number | null>(null)
  const handleUnauthorized = useCallback(() => setUser(null), [])

  useEffect(() => {
    function onHashChange() {
      setOfferId(parseOfferId(window.location.hash))
      setWalletRoute(isWalletRoute(window.location.hash))
      setLeaderboardRoute(isLeaderboardRoute(window.location.hash))
      setAdminRoute(isAdminRoute(window.location.hash))
      window.scrollTo(0, 0)
    }
    window.addEventListener('hashchange', onHashChange)
    return () => window.removeEventListener('hashchange', onHashChange)
  }, [])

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
  const [onboarding, setOnboarding] = useState<OnboardingDraft | null>(null)
  const [onboardingError, setOnboardingError] = useState('')
  const [surveyStatus, setSurveyStatus] = useState<PreferenceStatus | null>(null)
  const [survey, setSurvey] = useState<SurveyDraft | null>(null)
  const [surveyError, setSurveyError] = useState('')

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
      setWalletBalance(null)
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
    if (!user) {
      return
    }
    void sendAnalyticsEvent(apiURL, user.id, 'page_view', null)
  }, [user])

  useEffect(() => {
    if (!user) {
      return
    }
    fetch(`${apiURL}/api/wallet`, { credentials: 'include' })
      .then(async (response) => {
        if (!response.ok) {
          throw new Error('Unable to load wallet.')
        }
        return (await response.json()) as { balance: number }
      })
      .then((data) => setWalletBalance(data.balance))
      .catch(() => setWalletBalance(null))
  }, [user, walletRoute])

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setSearch(query.trim())
      setPage(1)
    }, 300)
    return () => window.clearTimeout(timer)
  }, [query])

  useEffect(() => {
    // Reload the list every time the user comes back from an offer page,
    // so statuses such as "In progress" are always fresh.
    if (!user || offerId !== null) {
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
  }, [user, search, platform, page, offerId])

  useEffect(() => {
    if (!user) {
      setOnboarding(null)
      return
    }
    fetch(`${apiURL}/api/preferences`, { credentials: 'include' })
      .then(async (response) => {
        if (!response.ok) {
          throw new Error('Unable to load your preferences.')
        }
        return (await response.json()) as {
          status: PreferenceStatus
          gender: string
          age_group: string
          device: string
        }
      })
      .then((preferences) => {
        if (preferences.device === 'ios' || preferences.device === 'android') {
          setPlatform(preferences.device)
        }
        if (preferences.status === 'pending') {
          setOnboarding({
            step: 1,
            gender: preferences.gender,
            age_group: preferences.age_group,
            device: preferences.device,
          })
        }
      })
      .catch((error: unknown) => {
        setOnboardingError(error instanceof Error ? error.message : 'Unable to load preferences.')
      })
  }, [user])

  useEffect(() => {
    if (!user) {
      setSurveyStatus(null)
      setSurvey(null)
      return
    }
    fetch(`${apiURL}/api/survey`, { credentials: 'include' })
      .then(async (response) => {
        if (!response.ok) {
          throw new Error('Unable to load the profile survey.')
        }
        return (await response.json()) as { status: PreferenceStatus }
      })
      .then((data) => setSurveyStatus(data.status))
      .catch(() => setSurveyStatus(null))
  }, [user])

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

  function updateOnboarding(values: Partial<OnboardingDraft>) {
    setOnboarding((current) => current ? { ...current, ...values } : current)
  }

  async function saveOnboarding(action: 'complete' | 'skip') {
    setOnboardingError('')
    try {
      const response = await fetch(`${apiURL}/api/preferences`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'include',
        body: JSON.stringify({
          action,
          gender: onboarding?.gender,
          age_group: onboarding?.age_group,
          device: onboarding?.device,
        }),
      })
      if (!response.ok) {
        throw new Error('Unable to save preferences.')
      }
      if (action === 'complete' && onboarding?.device) {
        setPlatform(onboarding.device === 'ios' || onboarding.device === 'android' ? onboarding.device : detectPlatform())
      }
      setOnboarding(null)
    } catch (error) {
      setOnboardingError(error instanceof Error ? error.message : 'Unable to save preferences.')
    }
  }

  function updateSurvey(values: Partial<SurveyDraft>) {
    setSurvey((current) => current ? { ...current, ...values } : current)
  }

  async function saveSurvey(action: 'complete' | 'skip') {
    setSurveyError('')
    try {
      const response = await fetch(`${apiURL}/api/survey`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'include',
        body: JSON.stringify({
          action,
          incent_experience: survey?.incent_experience,
          vpn_usage: survey?.vpn_usage,
          join_reason: survey?.join_reason,
        }),
      })
      if (!response.ok) {
        throw new Error('Unable to save the survey.')
      }
      const data = (await response.json()) as { status: PreferenceStatus }
      setSurveyStatus(data.status)
      setSurvey(null)
    } catch (error) {
      setSurveyError(error instanceof Error ? error.message : 'Unable to save the survey.')
    }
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
    <>
      <main className="app-shell">
      <nav className="topbar">
        <a className="brand" href="/" aria-label="EarnSaga Lite home">
          <span className="brand-mark">E</span>
          <span>EarnSaga <em>Lite</em></span>
        </a>
        <div className="account-actions">
          <a className="nav-link" href="#/leaderboard">Leaderboard</a>
          {user.is_admin && <a className="nav-link" href="#/admin">Analytics</a>}
          <a className="wallet-link" href="#/wallet">
            Wallet {walletBalance !== null && (
              <strong>{walletBalance.toLocaleString(undefined, { maximumFractionDigits: 2 })}</strong>
            )}
          </a>
          <span className="user-name">{user.name}</span>
          <button className="logout-button" type="button" onClick={() => void handleLogout()}>
            Sign out
          </button>
        </div>
      </nav>

      {offerId !== null ? (
        <OfferDetailPage
          apiURL={apiURL}
          offerId={offerId}
          onUnauthorized={handleUnauthorized}
          onOfferClick={() => void sendAnalyticsEvent(apiURL, user.id, 'click', offerId)}
        />
      ) : walletRoute ? (
        <WalletPage apiURL={apiURL} balance={walletBalance} onUnauthorized={handleUnauthorized} />
      ) : leaderboardRoute ? (
        <LeaderboardPage apiURL={apiURL} onUnauthorized={handleUnauthorized} />
      ) : adminRoute ? (
        <AdminAnalyticsPage apiURL={apiURL} onUnauthorized={handleUnauthorized} />
      ) : (
      <>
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

      {surveyStatus === 'pending' && (
        <section className="survey-card" aria-labelledby="survey-card-title">
          <div>
            <p className="eyebrow">Recommended for you</p>
            <h2 id="survey-card-title">Complete your profile survey</h2>
            <p>Answer 3 quick questions so we can understand you better. It is optional and takes about a minute.</p>
          </div>
          <div className="survey-card-actions">
            <button
              className="primary-button onboarding-next"
              type="button"
              onClick={() => {
                setSurveyError('')
                setSurvey({ step: 1, incent_experience: '', vpn_usage: '', join_reason: '' })
              }}
            >
              Start survey →
            </button>
            <button className="skip-button" type="button" onClick={() => void saveSurvey('skip')}>
              Not now
            </button>
          </div>
        </section>
      )}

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
            {offers.map((offer) => (
              <OfferCard
                key={offer.id}
                offer={offer}
                onImpression={() => void sendAnalyticsEvent(apiURL, user.id, 'impression', offer.id)}
              />
            ))}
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
      </>
      )}

      <footer>
        <span>EarnSaga Lite</span>
        <span>Signed in as {user.email}</span>
      </footer>
      </main>
      {onboarding && (
        <OnboardingModal
          draft={onboarding}
          error={onboardingError}
          onChange={updateOnboarding}
          onSkip={() => void saveOnboarding('skip')}
          onComplete={() => void saveOnboarding('complete')}
        />
      )}
      {survey && !onboarding && (
        <SurveyModal
          draft={survey}
          error={surveyError}
          onChange={updateSurvey}
          onSkip={() => void saveSurvey('skip')}
          onComplete={() => void saveSurvey('complete')}
        />
      )}
    </>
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

function OfferCard({ offer, onImpression }: { offer: Offer; onImpression: () => void }) {
  const cardRef = useRef<HTMLAnchorElement>(null)
  const impressionSent = useRef(false)

  useEffect(() => {
    const card = cardRef.current
    if (!card || typeof IntersectionObserver === 'undefined') {
      return
    }
    const observer = new IntersectionObserver((entries) => {
      if (!impressionSent.current && entries.some((entry) => entry.isIntersecting && entry.intersectionRatio >= 0.5)) {
        impressionSent.current = true
        onImpression()
        observer.disconnect()
      }
    }, { threshold: [0.5] })
    observer.observe(card)
    return () => observer.disconnect()
  }, [onImpression])

  const payout = offer.payout_coins.toLocaleString(undefined, {
    maximumFractionDigits: 2,
  })
  return (
    <a ref={cardRef} className="offer-card" href={`#/offers/${offer.id}`} aria-label={`View ${offer.name}`}>
      <div className="offer-card-top">
        <div className="offer-icon">
          {offer.icon_url ? <img src={offer.icon_url} alt="" /> : <span>{offer.name.charAt(0)}</span>}
        </div>
        <span className="badge-group">
          {offer.is_sandbox && <span className="test-badge">Test offer</span>}
          <span className="platform-badge">{offer.os}</span>
        </span>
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
      {offer.status === 'completed' && <span className="progress-label">Completed</span>}
    </a>
  )
}

function OfferGridSkeleton() {
  return (
    <div className="offer-grid" aria-label="Loading offers">
      {Array.from({ length: 6 }, (_, index) => <div className="offer-skeleton" key={index} />)}
    </div>
  )
}

function OnboardingModal({
  draft,
  error,
  onChange,
  onSkip,
  onComplete,
}: {
  draft: OnboardingDraft
  error: string
  onChange: (values: Partial<OnboardingDraft>) => void
  onSkip: () => void
  onComplete: () => void
}) {
  const isLastStep = draft.step === 3
  const title = draft.step === 1 ? 'What is your gender?' : draft.step === 2 ? 'How old are you?' : 'What device do you use?'
  const progress = `${(draft.step / 3) * 100}%`

  return (
    <div className="onboarding-backdrop" role="dialog" aria-modal="true" aria-labelledby="onboarding-title">
      <section className="onboarding-modal">
        <div className="onboarding-header">
          <div>
            <p className="eyebrow">Let&apos;s personalize your offers</p>
            <h2 id="onboarding-title">Question {draft.step} of 3</h2>
          </div>
          <button className="skip-button" type="button" onClick={onSkip}>Skip</button>
        </div>
        <div className="progress-track" aria-label={`Step ${draft.step} of 3`}>
          <span style={{ width: progress }} />
        </div>
        <div className="onboarding-question">
          <h3>{title}</h3>
          {draft.step === 1 && (
            <div className="onboarding-options">
              <Option label="♀  Female" selected={draft.gender === 'female'} onClick={() => onChange({ gender: 'female' })} />
              <Option label="♂  Male" selected={draft.gender === 'male'} onClick={() => onChange({ gender: 'male' })} />
              <Option label="Prefer not to say" selected={draft.gender === 'prefer_not_to_say'} onClick={() => onChange({ gender: 'prefer_not_to_say' })} />
            </div>
          )}
          {draft.step === 2 && (
            <div className="onboarding-options age-options">
              <Option label="16–20" selected={draft.age_group === '16_20'} onClick={() => onChange({ age_group: '16_20' })} />
              <Option label="21–29" selected={draft.age_group === '21_29'} onClick={() => onChange({ age_group: '21_29' })} />
              <Option label="30–49" selected={draft.age_group === '30_49'} onClick={() => onChange({ age_group: '30_49' })} />
              <Option label="50+" selected={draft.age_group === '50_plus'} onClick={() => onChange({ age_group: '50_plus' })} />
              <Option label="Prefer not to say" selected={draft.age_group === 'prefer_not_to_say'} onClick={() => onChange({ age_group: 'prefer_not_to_say' })} />
            </div>
          )}
          {draft.step === 3 && (
            <div className="onboarding-options device-options">
              <Option label="  iOS" selected={draft.device === 'ios'} onClick={() => onChange({ device: 'ios' })} />
              <Option label="▣  Android" selected={draft.device === 'android'} onClick={() => onChange({ device: 'android' })} />
              <Option label="I don't have either" selected={draft.device === 'neither'} onClick={() => onChange({ device: 'neither' })} />
            </div>
          )}
        </div>
        {error && <p className="auth-error" role="alert">{error}</p>}
        <div className="onboarding-actions">
          <button
            className="secondary-button"
            type="button"
            disabled={draft.step === 1}
            onClick={() => onChange({ step: (draft.step - 1) as OnboardingDraft['step'] })}
          >
            ← Back
          </button>
          <button
            className="primary-button onboarding-next"
            type="button"
            onClick={() => {
              if (isLastStep) {
                onComplete()
              } else {
                onChange({ step: (draft.step + 1) as OnboardingDraft['step'] })
              }
            }}
          >
            {isLastStep ? 'Finish →' : 'Next →'}
          </button>
        </div>
      </section>
    </div>
  )
}

function SurveyModal({
  draft,
  error,
  onChange,
  onSkip,
  onComplete,
}: {
  draft: SurveyDraft
  error: string
  onChange: (values: Partial<SurveyDraft>) => void
  onSkip: () => void
  onComplete: () => void
}) {
  const isLastStep = draft.step === 3
  const questions = {
    1: 'Have you worked with any incent app or website before?',
    2: 'Are you currently using a VPN or proxy?',
    3: 'What is your main reason for joining this platform?',
  } as const
  // Next stays disabled until the current question is answered, but Skip is always available.
  const answered =
    (draft.step === 1 && draft.incent_experience !== '') ||
    (draft.step === 2 && draft.vpn_usage !== '') ||
    (draft.step === 3 && draft.join_reason !== '')

  return (
    <div className="onboarding-backdrop" role="dialog" aria-modal="true" aria-labelledby="survey-title">
      <section className="onboarding-modal">
        <div className="onboarding-header">
          <div>
            <p className="eyebrow">Complete your profile survey</p>
            <h2 id="survey-title">Question {draft.step} of 3</h2>
          </div>
          <button className="skip-button" type="button" onClick={onSkip}>Skip survey</button>
        </div>
        <div className="progress-track" aria-label={`Step ${draft.step} of 3`}>
          <span style={{ width: `${(draft.step / 3) * 100}%` }} />
        </div>
        <div className="onboarding-question">
          <h3>{questions[draft.step]}</h3>
          {draft.step === 1 && (
            <div className="onboarding-options">
              <Option label="Yes, many times" selected={draft.incent_experience === 'many_times'} onClick={() => onChange({ incent_experience: 'many_times' })} />
              <Option label="Yes, a few times" selected={draft.incent_experience === 'few_times'} onClick={() => onChange({ incent_experience: 'few_times' })} />
              <Option label="No, never" selected={draft.incent_experience === 'never'} onClick={() => onChange({ incent_experience: 'never' })} />
              <Option label="Not sure" selected={draft.incent_experience === 'not_sure'} onClick={() => onChange({ incent_experience: 'not_sure' })} />
            </div>
          )}
          {draft.step === 2 && (
            <div className="onboarding-options">
              <Option label="Yes" selected={draft.vpn_usage === 'yes'} onClick={() => onChange({ vpn_usage: 'yes' })} />
              <Option label="No" selected={draft.vpn_usage === 'no'} onClick={() => onChange({ vpn_usage: 'no' })} />
            </div>
          )}
          {draft.step === 3 && (
            <div className="onboarding-options">
              <Option label="To earn rewards" selected={draft.join_reason === 'earn_rewards'} onClick={() => onChange({ join_reason: 'earn_rewards' })} />
              <Option label="To test the system" selected={draft.join_reason === 'test_system'} onClick={() => onChange({ join_reason: 'test_system' })} />
              <Option label="Other" selected={draft.join_reason === 'other'} onClick={() => onChange({ join_reason: 'other' })} />
            </div>
          )}
        </div>
        {error && <p className="auth-error" role="alert">{error}</p>}
        <div className="onboarding-actions">
          <button
            className="secondary-button"
            type="button"
            disabled={draft.step === 1}
            onClick={() => onChange({ step: (draft.step - 1) as SurveyDraft['step'] })}
          >
            ← Back
          </button>
          <button
            className="primary-button onboarding-next"
            type="button"
            disabled={!answered}
            onClick={() => {
              if (isLastStep) {
                onComplete()
              } else {
                onChange({ step: (draft.step + 1) as SurveyDraft['step'] })
              }
            }}
          >
            {isLastStep ? 'Finish →' : 'Next →'}
          </button>
        </div>
      </section>
    </div>
  )
}

function Option({ label, selected, onClick }: { label: string; selected: boolean; onClick: () => void }) {
  return (
    <button className={selected ? 'onboarding-option selected' : 'onboarding-option'} type="button" aria-pressed={selected} onClick={onClick}>
      <span className="option-indicator">{selected ? '●' : '○'}</span>
      <span>{label}</span>
    </button>
  )
}

export default App
