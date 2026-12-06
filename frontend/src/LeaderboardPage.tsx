import { useEffect, useMemo, useState } from 'react'

type Period = 'daily' | 'weekly' | 'alltime'

type LeaderboardEntry = {
  rank: number
  user_id: string
  name: string
  avatar_url: string
  coins: number
  is_current_user: boolean
}

type LeaderboardResponse = {
  period: Period
  entries: LeaderboardEntry[]
  my_rank: number
  my_coins: number
  resets_at: string
}

export function LeaderboardPage({
  apiURL,
  onUnauthorized,
}: {
  apiURL: string
  onUnauthorized: () => void
}) {
  const [period, setPeriod] = useState<Period>('daily')
  const [data, setData] = useState<LeaderboardResponse | null>(null)
  const [error, setError] = useState('')
  const [countdown, setCountdown] = useState('')

  useEffect(() => {
    const controller = new AbortController()
    setError('')
    fetch(`${apiURL}/api/leaderboard?period=${period}`, {
      credentials: 'include',
      signal: controller.signal,
    })
      .then(async (response) => {
        if (response.status === 401) {
          onUnauthorized()
          return
        }
        if (!response.ok) {
          throw new Error('Unable to load leaderboard.')
        }
        setData((await response.json()) as LeaderboardResponse)
      })
      .catch((reason: unknown) => {
        if (reason instanceof DOMException && reason.name === 'AbortError') {
          return
        }
        setError(reason instanceof Error ? reason.message : 'Unable to load leaderboard.')
      })
    return () => controller.abort()
  }, [apiURL, onUnauthorized, period])

  useEffect(() => {
    const stream = new EventSource(
      `${apiURL}/api/leaderboard/stream?period=${period}`,
      { withCredentials: true },
    )
    const onLeaderboard = (event: Event) => {
      const message = event as MessageEvent<string>
      try {
        setData(JSON.parse(message.data) as LeaderboardResponse)
      } catch {
        setError('Received an invalid leaderboard update.')
      }
    }
    stream.addEventListener('leaderboard', onLeaderboard)
    stream.onerror = () => {
      // EventSource reconnects automatically; keep the current list visible.
      setError('')
    }
    return () => {
      stream.removeEventListener('leaderboard', onLeaderboard)
      stream.close()
    }
  }, [apiURL, period])

  useEffect(() => {
    function updateCountdown() {
      if (!data?.resets_at) {
        setCountdown('')
        return
      }
      const remaining = new Date(data.resets_at).getTime() - Date.now()
      if (remaining <= 0) {
        setCountdown('Resetting…')
        return
      }
      const hours = Math.floor(remaining / 3_600_000)
      const minutes = Math.floor((remaining % 3_600_000) / 60_000)
      setCountdown(`${hours}h ${String(minutes).padStart(2, '0')}m`)
    }
    updateCountdown()
    const timer = window.setInterval(updateCountdown, 30_000)
    return () => window.clearInterval(timer)
  }, [data?.resets_at])

  const podium = useMemo(() => data?.entries.slice(0, 3) ?? [], [data])
  const rest = useMemo(() => data?.entries.slice(3) ?? [], [data])

  return (
    <section className="leaderboard-page">
      <a className="back-link" href="#/">← Back to offers</a>
      <header className="leaderboard-header">
        <div>
          <p className="eyebrow">Compete and earn</p>
          <h1>Leaderboard</h1>
          <p className="hero-text">See who is earning the most coins.</p>
        </div>
        {countdown && <span className="reset-label">Resets in {countdown} UTC</span>}
      </header>

      <div className="leaderboard-tabs" aria-label="Leaderboard period">
        {(['daily', 'weekly', 'alltime'] as Period[]).map((value) => (
          <button
            className={period === value ? 'platform-chip active' : 'platform-chip'}
            key={value}
            type="button"
            onClick={() => setPeriod(value)}
          >
            {value === 'alltime' ? 'All-Time' : value[0].toUpperCase() + value.slice(1)}
          </button>
        ))}
      </div>

      {error && <p className="state-message error-state">{error}</p>}
      {!error && data && data.entries.length === 0 && (
        <p className="state-message">No rewards have been credited yet. Be the first to earn!</p>
      )}
      {!error && data && data.entries.length > 0 && (
        <>
          <div className="leaderboard-podium">
            {podium.map((entry) => (
              <PodiumEntry entry={entry} key={entry.user_id} />
            ))}
          </div>
          <div className="leaderboard-list">
            {rest.map((entry) => <LeaderboardRow entry={entry} key={entry.user_id} />)}
          </div>
          {data.my_rank > 50 && (
            <p className="my-rank-note">Your rank: #{data.my_rank} · {formatCoins(data.my_coins)} Coins</p>
          )}
        </>
      )}
    </section>
  )
}

function PodiumEntry({ entry }: { entry: LeaderboardEntry }) {
  return (
    <article className={`podium-entry rank-${entry.rank} ${entry.is_current_user ? 'current' : ''}`}>
      <Avatar entry={entry} />
      <span className="podium-rank">#{entry.rank}</span>
      <strong>{entry.name || 'EarnSaga user'}</strong>
      <span className="podium-coins">{formatCoins(entry.coins)} Coins</span>
    </article>
  )
}

function LeaderboardRow({ entry }: { entry: LeaderboardEntry }) {
  return (
    <article className={`leaderboard-row ${entry.is_current_user ? 'current' : ''}`}>
      <span className="leaderboard-rank">#{entry.rank}</span>
      <Avatar entry={entry} />
      <strong>{entry.name || 'EarnSaga user'}</strong>
      <span className="leaderboard-coins">{formatCoins(entry.coins)} Coins</span>
    </article>
  )
}

function Avatar({ entry }: { entry: LeaderboardEntry }) {
  return (
    <span className="leaderboard-avatar">
      {entry.avatar_url ? <img src={entry.avatar_url} alt="" /> : (entry.name || 'E').charAt(0).toUpperCase()}
    </span>
  )
}

function formatCoins(value: number) {
  return value.toLocaleString(undefined, { maximumFractionDigits: 2 })
}
