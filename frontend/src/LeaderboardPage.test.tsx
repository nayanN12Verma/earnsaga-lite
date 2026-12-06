import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { LeaderboardPage } from './LeaderboardPage'

class FakeEventSource {
  static instances: FakeEventSource[] = []
  addEventListener = vi.fn()
  removeEventListener = vi.fn()
  close = vi.fn()
  onerror: (() => void) | null = null

  constructor(public url: string, public options: EventSourceInit) {
    FakeEventSource.instances.push(this)
  }
}

const response = {
  period: 'daily',
  entries: [{
    rank: 1,
    user_id: 'user-1',
    name: 'Top Player',
    avatar_url: '',
    coins: 125,
    is_current_user: true,
  }],
  my_rank: 1,
  my_coins: 125,
  resets_at: '2099-12-07T00:00:00Z',
}

describe('LeaderboardPage', () => {
  beforeEach(() => {
    FakeEventSource.instances = []
    vi.stubGlobal('EventSource', FakeEventSource)
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      ok: true,
      status: 200,
      json: async () => response,
    }))
  })

  it('loads the leaderboard and changes timeframe tabs', async () => {
    render(<LeaderboardPage apiURL="http://api.test" onUnauthorized={vi.fn()} />)

    expect(await screen.findByText('Top Player')).toBeInTheDocument()
    expect(screen.getByText('125 Coins')).toBeInTheDocument()
    expect(FakeEventSource.instances[0].url).toContain('period=daily')

    fireEvent.click(screen.getByRole('button', { name: 'Weekly' }))
    await waitFor(() => {
      expect(FakeEventSource.instances.at(-1)?.url).toContain('period=weekly')
    })
  })
})
