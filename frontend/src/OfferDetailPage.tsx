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
  is_sandbox: boolean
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
  onOfferClick,
}: {
  offerId: number
  apiURL: string
  onUnauthorized: () => void
  onOfferClick: () => void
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
      {state.kind === 'ready' && (
        <OfferDetailContent
          offer={state.offer}
          apiURL={apiURL}
          onUnauthorized={onUnauthorized}
          onOfferClick={onOfferClick}
        />
      )}
    </section>
  )
}

type StartResponse = {
  status: 'in_progress' | 'completed'
  tracking_url: string
  already_started: boolean
}

function OfferDetailContent({
  offer,
  apiURL,
  onUnauthorized,
  onOfferClick,
}: {
  offer: OfferDetail
  apiURL: string
  onUnauthorized: () => void
  onOfferClick: () => void
}) {
  const [expanded, setExpanded] = useState(false)
  const [status, setStatus] = useState<OfferStatus>(offer.status)
  const [starting, setStarting] = useState(false)
  const [startError, setStartError] = useState('')

  // Start (or re-open) the offer. The API is idempotent, so calling it again for an
  // offer that is already started just returns the saved tracking URL - never an error.
  async function openOffer() {
    if (starting) {
      return
    }
    setStarting(true)
    setStartError('')
    onOfferClick()
    // Open the tab right now, inside the click, so popup blockers allow it.
    // Once the API answers we point this tab at the advertiser's tracking URL.
    const tab = window.open('', '_blank')
    if (tab) {
      tab.opener = null
    }
    try {
      const response = await fetch(`${apiURL}/api/offers/${offer.id}/start`, {
        method: 'POST',
        credentials: 'include',
      })
      if (response.status === 401) {
        tab?.close()
        onUnauthorized()
        return
      }
      if (response.status === 409) {
        throw new Error('This offer is no longer available.')
      }
      if (!response.ok) {
        throw new Error('Unable to start this offer. Please try again.')
      }
      const data = (await response.json()) as StartResponse
      setStatus(data.status)
      if (tab) {
        tab.location.href = data.tracking_url
      } else {
        // The browser blocked the new tab; fall back to the current one.
        window.location.href = data.tracking_url
      }
    } catch (error) {
      tab?.close()
      setStartError(error instanceof Error ? error.message : 'Unable to start this offer.')
    } finally {
      setStarting(false)
    }
  }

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
            {offer.is_sandbox && <span className="test-badge">Test offer</span>}
            {status === 'completed' && <span className="progress-label">Completed</span>}
          </div>
          <h1>{offer.name}</h1>
          <div className="detail-payout">
            <span className="reward-label">Total payout</span>
            <strong>{payout} <small>Coins</small></strong>
          </div>
        </div>
        <div className="detail-cta-desktop">
          <OfferCTA status={status} busy={starting} onStart={() => void openOffer()} />
          {status === 'in_progress' && (
            <button className="link-button" type="button" onClick={() => void openOffer()}>
              Continue in a new tab ↗
            </button>
          )}
        </div>
      </header>
      {startError && <p className="auth-error" role="alert">{startError}</p>}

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
        <OfferCTA status={status} busy={starting} onStart={() => void openOffer()} />
        {status === 'in_progress' && (
          <button className="link-button" type="button" onClick={() => void openOffer()}>
            Continue in a new tab ↗
          </button>
        )}
      </div>
    </>
  )
}

export function OfferCTA({
  status,
  busy,
  onStart,
}: {
  status: OfferStatus
  busy?: boolean
  onStart?: () => void
}) {
  if (status === 'completed') {
    return <button className="cta-button completed" type="button" disabled>Completed</button>
  }
  if (status === 'in_progress') {
    return <button className="cta-button in-progress" type="button" disabled>In Progress</button>
  }
  return (
    <button className="cta-button" type="button" onClick={onStart} disabled={!onStart || busy}>
      {busy ? 'Starting…' : 'Start Offer'}
    </button>
  )
}

function formatCoins(value: number) {
  return value.toLocaleString(undefined, { maximumFractionDigits: 2 })
}
