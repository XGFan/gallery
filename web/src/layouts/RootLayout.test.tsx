import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import RootLayout from './RootLayout'

let sidebarMountCount = 0

vi.mock('../components/NavigationSidebar', () => ({
  default: ({ onOpenShuffleSettings, titleId }: { onOpenShuffleSettings?: () => void; titleId?: string }) => {
    sidebarMountCount += 1
    return (
      <aside data-testid="navigation-sidebar" aria-labelledby={titleId}>
        <span id={titleId}>Library</span>
        <button type="button" aria-label="Shuffle Settings" onClick={onOpenShuffleSettings}>
          Shuffle Settings
        </button>
      </aside>
    )
  }
}))

vi.mock('../components/TopBar', () => ({
  default: ({ onSidebarToggle, isSidebarOpen }: { onSidebarToggle?: () => void; isSidebarOpen?: boolean }) => (
    <button
      type="button"
      aria-label={isSidebarOpen ? 'Close Sidebar' : 'Open Sidebar'}
      aria-expanded={Boolean(isSidebarOpen)}
      onClick={onSidebarToggle}
    >
      {isSidebarOpen ? 'Close Sidebar' : 'Open Sidebar'}
    </button>
  )
}))

describe('RootLayout', () => {
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  beforeEach(() => {
    sidebarMountCount = 0
    let store: Record<string, string> = {}
    vi.stubGlobal('localStorage', {
      getItem: vi.fn((key: string) => store[key] ?? null),
      setItem: vi.fn((key: string, value: string) => {
        store[key] = value
      }),
      clear: vi.fn(() => {
        store = {}
      }),
      removeItem: vi.fn((key: string) => {
        delete store[key]
      })
    })
  })

  it('toggles the sidebar and opens/closes shuffle settings', async () => {
    const user = userEvent.setup()

    render(
      <RootLayout>
        <div>content</div>
      </RootLayout>
    )

    await user.click(screen.getByRole('button', { name: 'Open Sidebar' }))
    expect(screen.getByRole('button', { name: 'Close Sidebar' })).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Shuffle Settings' }))

    expect(screen.getByRole('dialog', { name: 'Shuffle Mode' })).toBeInTheDocument()
    expect(screen.getByText('Shuffle Mode')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Open Sidebar' })).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('dialog', { name: 'Shuffle Mode' })).not.toBeInTheDocument()
  })

  it('persists mixed mode choices across renders', async () => {
    const user = userEvent.setup()

    const { unmount } = render(
      <RootLayout>
        <div>content</div>
      </RootLayout>
    )

    await user.click(screen.getByRole('button', { name: 'Open Sidebar' }))
    await user.click(screen.getByRole('button', { name: 'Shuffle Settings' }))

    const mixedButton = screen.getByTestId('mixed-mode-mixed')
    const isolatedButton = screen.getByTestId('mixed-mode-isolated')

    expect(mixedButton).toHaveAttribute('aria-pressed', 'true')
    expect(isolatedButton).toHaveAttribute('aria-pressed', 'false')
    expect(mixedButton).toHaveAttribute('lang', 'zh-CN')
    expect(isolatedButton).toHaveAttribute('lang', 'zh-CN')

    await user.click(isolatedButton)

    expect(localStorage.getItem('mixed-mode')).toBe('false')
    expect(mixedButton).toHaveAttribute('aria-pressed', 'false')
    expect(isolatedButton).toHaveAttribute('aria-pressed', 'true')

    unmount()

    render(
      <RootLayout>
        <div>content</div>
      </RootLayout>
    )

    await user.click(screen.getByRole('button', { name: 'Open Sidebar' }))
    await user.click(screen.getByRole('button', { name: 'Shuffle Settings' }))

    expect(screen.getByTestId('mixed-mode-mixed')).toHaveAttribute('aria-pressed', 'false')
    expect(screen.getByTestId('mixed-mode-isolated')).toHaveAttribute('aria-pressed', 'true')
  })

  it('exposes aria-pressed on Shuffle Mode Web/App buttons, stores selection, and closes the modal', async () => {
    const user = userEvent.setup()

    render(
      <RootLayout>
        <div>content</div>
      </RootLayout>
    )

    await user.click(screen.getByRole('button', { name: 'Open Sidebar' }))
    await user.click(screen.getByRole('button', { name: 'Shuffle Settings' }))

    const webBtn = screen.getByRole('button', { name: 'Web' })
    const appBtn = screen.getByRole('button', { name: 'App' })
    expect(webBtn).toHaveAttribute('aria-pressed', 'true')
    expect(appBtn).toHaveAttribute('aria-pressed', 'false')

    await user.click(appBtn)

    expect(localStorage.getItem('shuffle-open-mode')).toBe('app')
    expect(screen.queryByRole('dialog', { name: 'Shuffle Mode' })).not.toBeInTheDocument()

    // Re-open Shuffle Mode and verify aria-pressed reflects the persisted App selection.
    await user.click(screen.getByRole('button', { name: 'Open Sidebar' }))
    await user.click(screen.getByRole('button', { name: 'Shuffle Settings' }))
    expect(screen.getByRole('button', { name: 'Web' })).toHaveAttribute('aria-pressed', 'false')
    expect(screen.getByRole('button', { name: 'App' })).toHaveAttribute('aria-pressed', 'true')
  })

  it('opens sidebar as a native dialog named Library, closes on cancel/backdrop, keeps it mounted, and restores focus', async () => {
    const user = userEvent.setup()

    render(
      <RootLayout>
        <div>content</div>
      </RootLayout>
    )

    const sidebarAside = screen.getByTestId('navigation-sidebar')
    const sidebarDialog = sidebarAside.closest('dialog')!
    const toggleBtn = screen.getByRole('button', { name: 'Open Sidebar' })

    expect(sidebarDialog).not.toHaveAttribute('open')
    expect(screen.queryByRole('dialog', { name: 'Library' })).not.toBeInTheDocument()

    await user.click(toggleBtn)
    expect(sidebarDialog).toHaveAttribute('open')
    expect(screen.getByRole('dialog', { name: 'Library' })).toBe(sidebarDialog)
    expect(sidebarDialog).toHaveFocus()

    // Native Escape triggers cancel on <dialog>.
    fireEvent(sidebarDialog, new Event('cancel', { cancelable: true }))
    expect(sidebarDialog).not.toHaveAttribute('open')
    expect(toggleBtn).toHaveFocus()

    // Re-open and close via backdrop click.
    await user.click(toggleBtn)
    expect(sidebarDialog).toHaveAttribute('open')
    fireEvent.mouseDown(sidebarDialog)
    fireEvent.mouseUp(sidebarDialog)
    fireEvent.click(sidebarDialog)
    expect(sidebarDialog).not.toHaveAttribute('open')
    expect(toggleBtn).toHaveFocus()

    // NavigationSidebar stayed mounted across open/close cycles (no remount).
    expect(screen.getByTestId('navigation-sidebar')).toBe(sidebarAside)
    expect(sidebarMountCount).toBeGreaterThan(0)
  })

  it('hands focus cleanly from sidebar to Shuffle Mode dialog without focusing main, and restores focus to sidebar toggle on close', async () => {
    const user = userEvent.setup()

    render(
      <RootLayout>
        <div>content</div>
      </RootLayout>
    )

    const toggleBtn = screen.getByRole('button', { name: 'Open Sidebar' })
    const focusSpy = vi.spyOn(toggleBtn, 'focus')

    await user.click(toggleBtn)
    focusSpy.mockClear()

    await user.click(screen.getByRole('button', { name: 'Shuffle Settings' }))

    const dialog = screen.getByRole('dialog', { name: 'Shuffle Mode' })
    expect(dialog.tagName).toBe('DIALOG')
    expect(dialog).toHaveAttribute('open')
    expect(dialog).toHaveFocus()
    // Sidebar close during handoff must not steal focus back to the toggle button in <main>.
    expect(focusSpy).not.toHaveBeenCalled()

    await user.click(within(dialog).getByRole('button', { name: 'Close' }))

    expect(screen.queryByRole('dialog', { name: 'Shuffle Mode' })).not.toBeInTheDocument()
    expect(toggleBtn).toHaveFocus()
  })
})
