import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { OfferCTA } from './OfferDetailPage'

describe('OfferCTA', () => {
  it('shows Start Offer and calls the handler when not started', () => {
    const onStart = vi.fn()
    render(<OfferCTA status="not_started" onStart={onStart} />)

    fireEvent.click(screen.getByRole('button', { name: 'Start Offer' }))
    expect(onStart).toHaveBeenCalledOnce()
  })

  it('shows a disabled In Progress state', () => {
    render(<OfferCTA status="in_progress" onStart={vi.fn()} />)

    const button = screen.getByRole('button', { name: 'In Progress' })
    expect(button).toBeDisabled()
  })

  it('shows a disabled Completed state', () => {
    render(<OfferCTA status="completed" />)

    expect(screen.getByRole('button', { name: 'Completed' })).toBeDisabled()
  })
})
