import { useState } from 'react'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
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

  it('opens a native dialog via showModal(), closes on cancel, and restores focus to opener', async () => {
    const user = userEvent.setup()
    const onCloseSpy = vi.fn()

    function Harness() {
      const [open, setOpen] = useState(false)
      return (
        <div>
          <button type="button" onClick={() => setOpen(true)}>
            Launch Modal
          </button>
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

    const trigger = screen.getByRole('button', { name: 'Launch Modal' })
    await user.click(trigger)

    const dialog = screen.getByRole('dialog', { name: 'Test Modal' })
    expect(dialog.tagName).toBe('DIALOG')
    expect(dialog).toHaveAttribute('open')

    // Native Escape dispatches a cancel event on the topmost <dialog>.
    fireEvent(dialog, new Event('cancel', { cancelable: true }))
    expect(onCloseSpy).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(trigger).toHaveFocus()
  })

  it('closes when clicking the dialog backdrop and not when clicking inside the panel', async () => {
    const user = userEvent.setup()
    const onCloseSpy = vi.fn()

    render(
      <Modal isOpen={true} onClose={onCloseSpy} title="Backdrop Modal">
        <button type="button">Inside Button</button>
      </Modal>
    )

    await user.click(screen.getByRole('button', { name: 'Inside Button' }))
    expect(onCloseSpy).not.toHaveBeenCalled()

    const dialog = screen.getByRole('dialog', { name: 'Backdrop Modal' })
    fireEvent.mouseDown(dialog)
    fireEvent.click(dialog)
    expect(onCloseSpy).toHaveBeenCalledTimes(1)
  })
})
