import { useEffect, useMemo, useState } from 'react'

type GroupBy = 'date' | 'offer' | 'date,offer'

type AnalyticsRow = {
  date?: string
  offer_id?: number
  offer_name?: string
  impressions: number
  clicks: number
  revenue: number
  dau: number
}

type AnalyticsResponse = {
  from: string
  to: string
  group_by: GroupBy
  rows: AnalyticsRow[]
  totals: {
    impressions: number
    clicks: number
    revenue: number
    dau: number
  }
}

function defaultFrom() {
  const date = new Date()
  date.setUTCDate(date.getUTCDate() - 6)
  return date.toISOString().slice(0, 10)
}

function defaultTo() {
  return new Date().toISOString().slice(0, 10)
}

export function AdminAnalyticsPage({
  apiURL,
  onUnauthorized,
}: {
  apiURL: string
  onUnauthorized: () => void
}) {
  const [from, setFrom] = useState(defaultFrom)
  const [to, setTo] = useState(defaultTo)
  const [offerIDs, setOfferIDs] = useState('')
  const [groupBy, setGroupBy] = useState<GroupBy>('date,offer')
  const [data, setData] = useState<AnalyticsResponse | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  async function load() {
    setLoading(true)
    setError('')
    const params = new URLSearchParams({ from, to, group_by: groupBy })
    if (offerIDs.trim()) {
      params.set('offer_ids', offerIDs.trim())
    }
    try {
      const response = await fetch(`${apiURL}/admin/analytics?${params.toString()}`, {
        credentials: 'include',
      })
      if (response.status === 401) {
        onUnauthorized()
        return
      }
      if (response.status === 403) {
        throw new Error('Admin access is required to view analytics.')
      }
      if (!response.ok) {
        throw new Error('Unable to load analytics.')
      }
      setData((await response.json()) as AnalyticsResponse)
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : 'Unable to load analytics.')
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void load()
    // Load the initial range once; the Apply button controls later requests.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const ctr = useMemo(() => {
    if (!data || data.totals.impressions === 0) {
      return 0
    }
    return (data.totals.clicks / data.totals.impressions) * 100
  }, [data])

  return (
    <section className="admin-page">
      <a className="back-link" href="#/">← Back to offers</a>
      <header className="admin-header">
        <div>
          <p className="eyebrow">Admin only</p>
          <h1>Analytics</h1>
          <p className="hero-text">Understand how users discover and complete offers.</p>
        </div>
      </header>

      <div className="analytics-filters">
        <label>From<input type="date" value={from} onChange={(event) => setFrom(event.target.value)} /></label>
        <label>To<input type="date" value={to} onChange={(event) => setTo(event.target.value)} /></label>
        <label>Offer IDs<input value={offerIDs} onChange={(event) => setOfferIDs(event.target.value)} placeholder="e.g. 73112,73114" /></label>
        <label>Group by
          <select value={groupBy} onChange={(event) => setGroupBy(event.target.value as GroupBy)}>
            <option value="date,offer">Date + offer</option>
            <option value="date">Date</option>
            <option value="offer">Offer</option>
          </select>
        </label>
        <button className="primary-button analytics-apply" type="button" onClick={() => void load()}>
          Apply
        </button>
      </div>

      {loading && <div className="analytics-loading">Loading analytics…</div>}
      {!loading && error && <p className="state-message error-state">{error}</p>}
      {!loading && !error && data && (
        <>
          <div className="analytics-summary">
            <Metric label="Impressions" value={data.totals.impressions.toLocaleString()} />
            <Metric label="Clicks" value={data.totals.clicks.toLocaleString()} />
            <Metric label="CTR" value={`${ctr.toFixed(2)}%`} />
            <Metric label="Revenue" value={`${formatCoins(data.totals.revenue)} Coins`} />
            <Metric label="DAU" value={data.totals.dau.toLocaleString()} />
          </div>
          <div className="analytics-chart" aria-label="Impressions and clicks chart">
            {data.rows.slice(0, 14).map((row) => {
              const max = Math.max(row.impressions, row.clicks, 1)
              return (
                <div className="chart-column" key={`${row.date ?? ''}-${row.offer_id ?? 'all'}`}>
                  <div className="chart-bars">
                    <span className="bar impressions" style={{ height: `${(row.impressions / max) * 100}%` }} />
                    <span className="bar clicks" style={{ height: `${(row.clicks / max) * 100}%` }} />
                  </div>
                  <small>{row.date ?? row.offer_name ?? `Offer ${row.offer_id}`}</small>
                </div>
              )
            })}
          </div>
          <div className="analytics-table-wrap">
            <table className="analytics-table">
              <thead><tr><th>Date</th><th>Offer</th><th>Impressions</th><th>Clicks</th><th>Revenue</th><th>DAU</th></tr></thead>
              <tbody>
                {data.rows.map((row) => (
                  <tr key={`${row.date ?? ''}-${row.offer_id ?? 'all'}`}>
                    <td>{row.date || 'All dates'}</td>
                    <td>{row.offer_name || (row.offer_id ? `Offer ${row.offer_id}` : 'All offers')}</td>
                    <td>{row.impressions.toLocaleString()}</td>
                    <td>{row.clicks.toLocaleString()}</td>
                    <td>{formatCoins(row.revenue)}</td>
                    <td>{row.dau.toLocaleString()}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
    </section>
  )
}

function Metric({ label, value }: { label: string; value: string }) {
  return <div className="analytics-metric"><span>{label}</span><strong>{value}</strong></div>
}

function formatCoins(value: number) {
  return value.toLocaleString(undefined, { maximumFractionDigits: 2 })
}
