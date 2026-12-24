import { useState } from 'react'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Modal } from './Modal'

describe('Modal', () => {
  afterEach(() => {
    cleanup()
  })

  it('generates unique title IDs for concurrent modals and omits aria-labelledby when title is absent', () => {
    render(
      <>
        <Modal isOpen={true} onClose={() => {}} title="First Dialog">
          <button type="button">First Action</button>
        </Modal>
        <Modal isOpen={true} onClose={() => {}} title="Second Dialog">
          <button type="button">Second Action</button>
        </Modal>
        <Modal isOpen={true} onClose={() => {}}>
          <button type="button">Untitled Action</button>
        </Modal>
      </>
    )

    const dialogs = screen.getAllByRole('dialog')
    expect(dialogs).toHaveLength(3)

    const firstId = dialogs[0].getAttribute('aria-labelledby')
    const secondId = dialogs[1].getAttribute('aria-labelledby')
    expect(firstId).toBeTruthy()
    expect(secondId).toBeTruthy()
    expect(firstId).not.toBe(secondId)
    expect(firstId).not.toBe('modal-title')
    expect(secondId).not.toBe('modal-title')
    expect(document.getElementById(firstId!)).toHaveTextContent('First Dialog')
    expect(document.getElementById(secondId!)).toHaveTextContent('Second Dialog')

    expect(dialogs[2]).not.toHaveAttribute('aria-labelledby')
  })

  it('moves focus inside on open, traps Tab, closes on Escape only when open, and restores focus', async () => {
    const user = userEvent.setup()
    const onCloseSpy = vi.fn()

    function Harness() {
      const [open, setOpen] = useState(false)
      return (
        <div>
          <main data-testid="main-region">
            <button type="button" onClick={() => setOpen(true)}>
              Launch Modal
            </button>
          </main>
          <Modal
            isOpen={open}
            onClose={() => {
              onCloseSpy()
              setOpen(false)
            }}
            title="Test Modal"
          >
            <button type="button">Confirm</button>
          </Modal>
        </div>
      )
    }

    render(<Harness />)

    // Escape while closed should not trigger onClose.
    await user.keyboard('{Escape}')
    expect(onCloseSpy).not.toHaveBeenCalled()

    const trigger = screen.getByRole('button', { name: 'Launch Modal' })
    await user.click(trigger)

    const closeButton = screen.getByRole('button', { name: 'Close' })
    const confirmButton = screen.getByRole('button', { name: 'Confirm' })
    expect(closeButton).toHaveFocus()
    expect(screen.getByTestId('main-region')).toHaveAttribute('inert')

    await user.tab()
    expect(confirmButton).toHaveFocus()
    await user.tab()
    expect(closeButton).toHaveFocus()

    await user.keyboard('{Escape}')
    expect(onCloseSpy).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(screen.getByTestId('main-region')).not.toHaveAttribute('inert')
    expect(trigger).toHaveFocus()
  })
})
