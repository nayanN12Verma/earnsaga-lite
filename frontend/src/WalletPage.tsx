import { useEffect, useState } from 'react'

type WalletTransaction = {
  id: number
  amount: number
  type: 'credit' | 'debit'
  source: string
  offer_id?: number
  offer_name: string
  offer_icon: string
  goal_id?: number
  goal_title: string
  description: string
  created_at: string
}

type TransactionsResponse = {
  transactions: WalletTransaction[]
  total: number
  page: number
  limit: number
}

type Filter = 'all' | 'credit' | 'debit'

export function WalletPage({
  apiURL,
  balance,
  onUnauthorized,
}: {
  apiURL: string
  balance: number | null
  onUnauthorized: () => void
}) {
  const [filter, setFilter] = useState<Filter>('all')
  const [page, setPage] = useState(1)
  const [transactions, setTransactions] = useState<TransactionsResponse>({
    transactions: [],
    total: 0,
    page: 1,
    limit: 10,
  })
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setError('')
    const params = new URLSearchParams({
      type: filter,
      page: String(page),
      limit: '10',
    })
    fetch(`${apiURL}/api/wallet/transactions?${params.toString()}`, {
      credentials: 'include',
      signal: controller.signal,
    })
      .then(async (response) => {
        if (response.status === 401) {
          onUnauthorized()
          return
        }
        if (!response.ok) {
          throw new Error('Unable to load transactions.')
        }
        setTransactions((await response.json()) as TransactionsResponse)
      })
      .catch((reason: unknown) => {
        if (reason instanceof DOMException && reason.name === 'AbortError') {
          return
        }
        setError(reason instanceof Error ? reason.message : 'Unable to load transactions.')
      })
      .finally(() => setLoading(false))
    return () => controller.abort()
  }, [apiURL, filter, onUnauthorized, page])

  const totalPages = Math.max(1, Math.ceil(transactions.total / transactions.limit))

  return (
    <section className="wallet-page">
      <a className="back-link" href="#/">← Back to offers</a>
      <header className="wallet-header">
        <div>
          <p className="eyebrow">Your rewards</p>
          <h1>Wallet</h1>
          <p className="hero-text">Track every reward you have earned.</p>
        </div>
        <div className="balance-card">
          <span>Balance</span>
          <strong>{balance === null ? '—' : formatCoins(balance)} <small>Coins</small></strong>
        </div>
      </header>

      <section className="transactions-section" aria-labelledby="transactions-heading">
        <div className="transactions-toolbar">
          <h2 id="transactions-heading">Transactions</h2>
          <div className="transaction-filters" aria-label="Filter transactions">
            {(['all', 'credit', 'debit'] as Filter[]).map((value) => (
              <button
                className={filter === value ? 'platform-chip active' : 'platform-chip'}
                key={value}
                type="button"
                onClick={() => {
                  setFilter(value)
                  setPage(1)
                }}
              >
                {value === 'all' ? 'All' : value === 'credit' ? 'Credits' : 'Debits'}
              </button>
            ))}
          </div>
        </div>

        {loading && <div className="transaction-skeleton" aria-label="Loading transactions" />}
        {!loading && error && <p className="state-message error-state">{error}</p>}
        {!loading && !error && transactions.transactions.length === 0 && (
          <p className="state-message">No transactions yet. Complete an offer to earn coins.</p>
        )}
        {!loading && !error && transactions.transactions.length > 0 && (
          <div className="transaction-list">
            {transactions.transactions.map((transaction) => (
              <article className="transaction-row" key={transaction.id}>
                <div className="transaction-icon">
                  {transaction.offer_icon
                    ? <img src={transaction.offer_icon} alt="" />
                    : <span>{transaction.offer_name.charAt(0) || 'E'}</span>}
                </div>
                <div className="transaction-details">
                  <strong>{transaction.offer_name || 'EarnSaga reward'}</strong>
                  <span>{transaction.goal_title || transaction.description}</span>
                  <time dateTime={transaction.created_at}>{formatDate(transaction.created_at)}</time>
                </div>
                <strong className={`transaction-amount ${transaction.type}`}>
                  {transaction.type === 'credit' ? '+' : '-'}{formatCoins(transaction.amount)}
                  <small> Coins</small>
                </strong>
              </article>
            ))}
          </div>
        )}

        {!loading && !error && totalPages > 1 && (
          <div className="pagination">
            <button type="button" disabled={page === 1} onClick={() => setPage((value) => value - 1)}>
              Previous
            </button>
            <span>Page {page} of {totalPages}</span>
            <button type="button" disabled={page === totalPages} onClick={() => setPage((value) => value + 1)}>
              Next
            </button>
          </div>
        )}
      </section>
    </section>
  )
}

function formatCoins(value: number) {
  return value.toLocaleString(undefined, { maximumFractionDigits: 2 })
}

function formatDate(value: string) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) {
    return value
  }
  return date.toLocaleString(undefined, {
    dateStyle: 'medium',
    timeStyle: 'short',
  })
}
