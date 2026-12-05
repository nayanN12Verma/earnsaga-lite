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

const apiURL = import.meta.env.VITE_API_URL ?? 'http://localhost:8080'

function App() {
  const [user, setUser] = useState<User | null>(null)
  const [authChecking, setAuthChecking] = useState(true)
  const [authError, setAuthError] = useState('')
  const [backendStatus, setBackendStatus] = useState<ServiceStatus>('checking')
  const [health, setHealth] = useState<HealthResponse | null>(null)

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

      <section className="hero">
        <div className="hero-copy">
          <p className="eyebrow">Play. Complete. Earn.</p>
          <h1>Your rewards journey starts here.</h1>
          <p className="hero-text">
            Discover tasks, complete offers, and build your rewards balance in
            one simple place.
          </p>
          <button className="primary-button" type="button" disabled>
            Explore offers <span>→</span>
          </button>
          <p className="muted-note">Signed in as {user.email}</p>
        </div>

        <div className="status-card">
          <div className="card-heading">
            <span className="live-dot" />
            <span>System status</span>
          </div>
          <h2>{backendStatus === 'online' ? 'Everything is ready.' : 'Connecting to services…'}</h2>
          <p>We are setting up the foundations for your earning experience.</p>
          <div className="service-list">
            <ServiceRow label="Go backend" status={backendStatus} />
            <ServiceRow label="PostgreSQL" status={health?.dependencies?.postgres === 'ok' ? 'online' : backendStatus === 'checking' ? 'checking' : 'offline'} />
            <ServiceRow label="Redis cache" status={health?.dependencies?.redis === 'ok' ? 'online' : backendStatus === 'checking' ? 'checking' : 'offline'} />
          </div>
        </div>
      </section>

      <footer>
        <span>EarnSaga Lite</span>
        <span>Rewards made simple.</span>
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

export default App
