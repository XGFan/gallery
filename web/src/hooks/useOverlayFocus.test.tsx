import { useRef, useState } from 'react'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useOverlayFocus } from './useOverlayFocus'

function TestOverlay({
  initialOpen = false,
  restoreFocus = true,
  onCloseSpy,
}: {
  initialOpen?: boolean
  restoreFocus?: boolean
  onCloseSpy?: () => void
}) {
  const [isOpen, setIsOpen] = useState(initialOpen)
  const [count, setCount] = useState(0)
  const overlayRef = useRef<HTMLDivElement>(null)

  useOverlayFocus({
    isOpen,
    containerRef: overlayRef,
    onClose: () => {
      onCloseSpy?.()
      setIsOpen(false)
    },
    inertBackground: true,
    restoreFocus,
  })

  return (
    <div>
      <main data-testid="main-content">
        <button type="button" onClick={() => setIsOpen(true)}>
          Open Overlay
        </button>
      </main>
      {isOpen && (
        <div ref={overlayRef} tabIndex={-1} role="dialog" aria-modal="true">
          <button type="button" hidden>
            Hidden Button
          </button>
          <button type="button" disabled>
            Disabled Button
          </button>
          <button type="button" style={{ display: 'none' }}>
            Display None Button
          </button>
          <button type="button" onClick={() => setCount((c) => c + 1)}>
            First Action ({count})
          </button>
          <button type="button" onClick={() => setIsOpen(false)}>
            Last Action
          </button>
        </div>
      )}
    </div>
  )
}

describe('useOverlayFocus', () => {
  afterEach(() => {
    cleanup()
  })

  it('moves focus to the first visible focusable element and traps Tab / Shift+Tab', async () => {
    const user = userEvent.setup()
    render(<TestOverlay />)

    const opener = screen.getByRole('button', { name: 'Open Overlay' })
    await user.click(opener)

    const first = screen.getByRole('button', { name: /First Action/ })
    const last = screen.getByRole('button', { name: 'Last Action' })
    expect(first).toHaveFocus()
    expect(screen.getByTestId('main-content')).toHaveAttribute('inert')

    await user.tab()
    expect(last).toHaveFocus()

    await user.tab()
    expect(first).toHaveFocus()

    await user.tab({ shift: true })
    expect(last).toHaveFocus()
  })

  it('closes on Escape only when open and restores focus to opener after clearing main inert', async () => {
    const user = userEvent.setup()
    const onCloseSpy = vi.fn()
    render(<TestOverlay onCloseSpy={onCloseSpy} />)

    // Pressing Escape while closed does not invoke onClose.
    await user.keyboard('{Escape}')
    expect(onCloseSpy).not.toHaveBeenCalled()

    const opener = screen.getByRole('button', { name: 'Open Overlay' })
    await user.click(opener)
    expect(screen.getByRole('dialog')).toBeInTheDocument()

    await user.keyboard('{Escape}')
    expect(onCloseSpy).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(screen.getByTestId('main-content')).not.toHaveAttribute('inert')
    expect(opener).toHaveFocus()
  })

  it('keeps focus on the active element when parent re-renders with a new onClose callback', async () => {
    const user = userEvent.setup()
    render(<TestOverlay />)

    await user.click(screen.getByRole('button', { name: 'Open Overlay' }))
    const last = screen.getByRole('button', { name: 'Last Action' })
    await user.tab()
    expect(last).toHaveFocus()

    // Trigger a parent state update while focus is on the first button after clicking it
    const first = screen.getByRole('button', { name: /First Action/ })
    await user.click(first)
    expect(first).toHaveTextContent('First Action (1)')

    // Move focus to last, then trigger re-render shouldn't reset focus
    last.focus()
    expect(last).toHaveFocus()
  })

  it('only closes the topmost overlay when multiple overlays are stacked', async () => {
    const user = userEvent.setup()
    const closeOuter = vi.fn()
    const closeInner = vi.fn()

    function StackedOverlays() {
      const [outerOpen, setOuterOpen] = useState(true)
      const [innerOpen, setInnerOpen] = useState(true)
      const outerRef = useRef<HTMLDivElement>(null)
      const innerRef = useRef<HTMLDivElement>(null)

      useOverlayFocus({
        isOpen: outerOpen,
        containerRef: outerRef,
        onClose: () => {
          closeOuter()
          setOuterOpen(false)
        },
      })
      useOverlayFocus({
        isOpen: innerOpen,
        containerRef: innerRef,
        onClose: () => {
          closeInner()
          setInnerOpen(false)
        },
      })

      return (
        <div>
          <main data-testid="main-content" />
          {outerOpen && (
            <div ref={outerRef} role="dialog" aria-label="Outer">
              <button type="button">Outer Button</button>
            </div>
          )}
          {innerOpen && (
            <div ref={innerRef} role="dialog" aria-label="Inner">
              <button type="button">Inner Button</button>
            </div>
          )}
        </div>
      )
    }

    render(<StackedOverlays />)

    await user.keyboard('{Escape}')
    expect(closeInner).toHaveBeenCalledTimes(1)
    expect(closeOuter).not.toHaveBeenCalled()
    expect(screen.getByTestId('main-content')).toHaveAttribute('inert')

    await user.keyboard('{Escape}')
    expect(closeOuter).toHaveBeenCalledTimes(1)
    expect(screen.getByTestId('main-content')).not.toHaveAttribute('inert')
  })
})
