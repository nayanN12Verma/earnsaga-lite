import { useEffect, useState } from 'react'

type ServiceStatus = 'checking' | 'online' | 'offline'

type HealthResponse = {
  status: string
  dependencies?: {
    postgres: string
    redis: string
  }
}

const apiURL = import.meta.env.VITE_API_URL ?? 'http://localhost:8080'

function App() {
  const [backendStatus, setBackendStatus] = useState<ServiceStatus>('checking')
  const [health, setHealth] = useState<HealthResponse | null>(null)

  useEffect(() => {
    fetch(`${apiURL}/api/health`)
      .then(async (response) => {
        const data = (await response.json()) as HealthResponse
        setHealth(data)
        setBackendStatus(response.ok ? 'online' : 'offline')
      })
      .catch(() => setBackendStatus('offline'))
  }, [])

  return (
    <main className="app-shell">
      <nav className="topbar">
        <a className="brand" href="/" aria-label="EarnSaga Lite home">
          <span className="brand-mark">E</span>
          <span>EarnSaga <em>Lite</em></span>
        </a>
        <span className="phase-badge">Build phase 1</span>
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
          <p className="muted-note">Google Sign-In will be enabled in Phase 2.</p>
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
