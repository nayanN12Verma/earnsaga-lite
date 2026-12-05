import { useEffect, useState } from 'react'

export type OfferStatus = 'not_started' | 'in_progress' | 'completed'

export type OfferGoal = {
  id: number
  title: string
  instructions: string
  reward_coins: number
  completed: boolean
}

export type OfferDetail = {
  id: number
  name: string
  description: string
  icon_url: string
  offer_type: string
  os: string
  payout_coins: number
  status: OfferStatus
  goals: OfferGoal[]
}

type LoadState =
  | { kind: 'loading' }
  | { kind: 'not_found' }
  | { kind: 'error'; message: string }
  | { kind: 'ready'; offer: OfferDetail }

const DESCRIPTION_PREVIEW_LENGTH = 220

export function OfferDetailPage({
  offerId,
  apiURL,
  onUnauthorized,
}: {
  offerId: number
  apiURL: string
  onUnauthorized: () => void
}) {
  const [state, setState] = useState<LoadState>({ kind: 'loading' })

  useEffect(() => {
    const controller = new AbortController()
    setState({ kind: 'loading' })
    fetch(`${apiURL}/api/offers/${offerId}`, {
      credentials: 'include',
      signal: controller.signal,
    })
      .then(async (response) => {
        if (response.status === 401) {
          onUnauthorized()
          return
        }
        if (response.status === 404 || response.status === 400) {
          setState({ kind: 'not_found' })
          return
        }
        if (!response.ok) {
          throw new Error('Unable to load this offer.')
        }
        setState({ kind: 'ready', offer: (await response.json()) as OfferDetail })
      })
      .catch((error: unknown) => {
        if (error instanceof DOMException && error.name === 'AbortError') {
          return
        }
        setState({
          kind: 'error',
          message: error instanceof Error ? error.message : 'Unable to load this offer.',
        })
      })
    return () => controller.abort()
  }, [apiURL, offerId, onUnauthorized])

  return (
    <section className="offer-detail" aria-live="polite">
      <a className="back-link" href="#/">← Back to offers</a>
      {state.kind === 'loading' && <div className="detail-skeleton" aria-label="Loading offer" />}
      {state.kind === 'not_found' && (
        <p className="state-message">This offer is not available any more.</p>
      )}
      {state.kind === 'error' && <p className="state-message error-state">{state.message}</p>}
      {state.kind === 'ready' && <OfferDetailContent offer={state.offer} />}
    </section>
  )
}

function OfferDetailContent({ offer }: { offer: OfferDetail }) {
  const [expanded, setExpanded] = useState(false)
  const payout = formatCoins(offer.payout_coins)
  const isLong = offer.description.length > DESCRIPTION_PREVIEW_LENGTH
  const description = offer.description || 'Complete the steps below to earn rewards.'
  const shownDescription =
    isLong && !expanded ? `${offer.description.slice(0, DESCRIPTION_PREVIEW_LENGTH).trimEnd()}…` : description

  return (
    <>
      <header className="detail-header">
        <div className="detail-icon">
          {offer.icon_url ? <img src={offer.icon_url} alt="" /> : <span>{offer.name.charAt(0)}</span>}
        </div>
        <div className="detail-title">
          <div className="detail-badges">
            <span className="platform-badge">{offer.os}</span>
            {offer.status === 'completed' && <span className="progress-label">Completed</span>}
          </div>
          <h1>{offer.name}</h1>
          <div className="detail-payout">
            <span className="reward-label">Total payout</span>
            <strong>{payout} <small>Coins</small></strong>
          </div>
        </div>
        <div className="detail-cta-desktop">
          <OfferCTA status={offer.status} />
        </div>
      </header>

      <section className="detail-block" aria-labelledby="about-heading">
        <h2 id="about-heading">About this offer</h2>
        <p className="detail-description">{shownDescription}</p>
        {isLong && (
          <button className="link-button" type="button" onClick={() => setExpanded((value) => !value)}>
            {expanded ? 'Show less' : 'Read more'}
          </button>
        )}
      </section>

      <section className="detail-block" aria-labelledby="goals-heading">
        <h2 id="goals-heading">Steps to earn ({offer.goals.length})</h2>
        {offer.goals.length === 0 ? (
          <p className="state-message">No steps are listed for this offer.</p>
        ) : (
          <ol className="goal-list">
            {offer.goals.map((goal, index) => (
              <li className={goal.completed ? 'goal-item done' : 'goal-item'} key={goal.id}>
                <span className="goal-marker" aria-hidden="true">{goal.completed ? '✓' : index + 1}</span>
                <div className="goal-body">
                  <div className="goal-heading">
                    <h3>{goal.title}</h3>
                    {goal.reward_coins > 0 && (
                      <span className="goal-reward">+{formatCoins(goal.reward_coins)} Coins</span>
                    )}
                  </div>
                  {/* Rendered as plain text: React escapes it, so markup can never run. */}
                  {goal.instructions && <p className="goal-instructions">{goal.instructions}</p>}
                  {goal.completed && <span className="goal-done-label">Completed</span>}
                </div>
              </li>
            ))}
          </ol>
        )}
      </section>

      <div className="detail-cta-sticky">
        <OfferCTA status={offer.status} />
      </div>
    </>
  )
}

export function OfferCTA({ status, onStart }: { status: OfferStatus; onStart?: () => void }) {
  if (status === 'completed') {
    return <button className="cta-button completed" type="button" disabled>Completed</button>
  }
  if (status === 'in_progress') {
    return <button className="cta-button in-progress" type="button" disabled>In Progress</button>
  }
  return (
    <button className="cta-button" type="button" onClick={onStart} disabled={!onStart}>
      Start Offer
    </button>
  )
}

function formatCoins(value: number) {
  return value.toLocaleString(undefined, { maximumFractionDigits: 2 })
}
