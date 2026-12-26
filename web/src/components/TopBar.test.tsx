import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ImgData, Mode } from '../types'
import { Album, generatePath } from '../dto'
import TopBar from './TopBar'

const mockNavigate = vi.fn()
let loaderData: unknown

vi.mock('react-router-dom', async () => {
  const actual = await vi.importActual<typeof import('react-router-dom')>('react-router-dom')
  return {
    ...actual,
    useLoaderData: () => loaderData,
    useNavigate: () => mockNavigate
  }
})

const nestedImages: ImgData[] = [
  {
    key: 'cats/sub/child.jpg',
    src: '/file/cats/sub/child.jpg',
    imageType: 'image',
    name: 'child',
    width: 100,
    height: 100
  }
]

function renderTopBar(mode: Mode = 'image', path = 'cats') {
  loaderData = {
    data: new Album(mode, generatePath(path), nestedImages)
  }

  return render(<TopBar />)
}

async function expandSwitcher(user: ReturnType<typeof userEvent.setup>) {
  const header = screen.getByRole('banner')
  const buttons = within(header).getAllByRole('button')
  await user.click(buttons[buttons.length - 1])
}

describe('TopBar', () => {
  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  beforeEach(() => {
    let store: Record<string, string> = {}

    mockNavigate.mockReset()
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

    vi.stubGlobal('ResizeObserver', class {
      observe() {}
      disconnect() {}
    })

    Object.defineProperty(window, 'matchMedia', {
      writable: true,
      value: vi.fn().mockReturnValue({
        matches: false,
        addEventListener: vi.fn(),
        removeEventListener: vi.fn()
      })
    })
  })

  it('keeps the current mode last when the switcher expands', async () => {
    const user = userEvent.setup()

    renderTopBar('image')
    await expandSwitcher(user)

    const modeLabels = within(screen.getByRole('banner'))
      .getAllByRole('button')
      .map((button) => button.textContent?.trim() ?? '')
      .filter((label) => ['Albums', 'Shuffle', 'Photos'].includes(label))

    expect(modeLabels).toEqual(['Albums', 'Shuffle', 'Photos'])
  })

  it('uses React Router navigation for shuffle in web mode', async () => {
    const user = userEvent.setup()

    localStorage.setItem('shuffle-open-mode', 'web')
    renderTopBar('image')

    await expandSwitcher(user)
    await user.click(screen.getByRole('button', { name: 'Shuffle' }))

    expect(mockNavigate).toHaveBeenCalledWith('/cats?mode=random')
  })

  it('hands shuffle off to tinyviewer when app mode is selected', async () => {
    const user = userEvent.setup()
    const location = { href: 'http://localhost/' } as Location

    localStorage.setItem('shuffle-open-mode', 'app')
    vi.spyOn(window, 'location', 'get').mockReturnValue(location)
    renderTopBar('image')

    await expandSwitcher(user)
    await user.click(screen.getByRole('button', { name: 'Shuffle' }))

    expect(location.href).toBe('tinyviewer://cats')
    expect(mockNavigate).not.toHaveBeenCalled()
  })

  it('provides accessible names for Home and collapsed view-mode switcher', () => {
    renderTopBar('image', '')

    expect(screen.getByRole('button', { name: 'Home' })).toBeInTheDocument()
    const switcher = screen.getByRole('button', { name: 'View mode: Photos' })
    expect(switcher).toHaveAttribute('aria-expanded', 'false')
  })

  it('does not auto-expand breadcrumbs on Tab, expands on Enter, focuses first parent, and collapses on Escape', async () => {
    const user = userEvent.setup()
    renderTopBar('image', 'holiday/2024/summer')

    // Tab to Home -> Tab to "..."
    await user.tab()
    expect(screen.getByRole('button', { name: 'Home' })).toHaveFocus()

    await user.tab()
    const ellipsis = screen.getByRole('button', { name: 'Expand full path' })
    expect(ellipsis).toHaveFocus()
    expect(ellipsis).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByRole('button', { name: 'holiday' })).not.toBeInTheDocument()

    // Enter expands and focuses the first parent directory
    await user.keyboard('{Enter}')
    const holidayBtn = screen.getByRole('button', { name: 'holiday' })
    expect(holidayBtn).toBeInTheDocument()
    expect(holidayBtn).toHaveFocus()
    expect(screen.getByRole('button', { name: '2024' })).toBeInTheDocument()

    // Escape collapses and returns focus to "..." without re-expanding
    await user.keyboard('{Escape}')
    const collapsedEllipsis = screen.getByRole('button', { name: 'Expand full path' })
    expect(collapsedEllipsis).toHaveAttribute('aria-expanded', 'false')
    expect(collapsedEllipsis).toHaveFocus()
    expect(screen.queryByRole('button', { name: 'holiday' })).not.toBeInTheDocument()

    // Clicking "..." also expands and allows navigating to a parent
    await user.click(collapsedEllipsis)
    await user.click(screen.getByRole('button', { name: 'holiday' }))
    expect(mockNavigate).toHaveBeenCalledWith('/holiday?mode=album')
  })

  it('does not auto-expand view-mode switcher on Tab, expands on Enter, and collapses on Escape', async () => {
    const user = userEvent.setup()
    renderTopBar('image', 'cats')

    // Tab through Home -> collapsed view-mode switcher (cats is disabled current page)
    await user.tab()
    expect(screen.getByRole('button', { name: 'Home' })).toHaveFocus()
    await user.tab()

    const switcher = screen.getByRole('button', { name: 'View mode: Photos' })
    expect(switcher).toHaveFocus()
    expect(switcher).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByRole('button', { name: 'Albums' })).not.toBeInTheDocument()

    // Enter expands and focuses the first mode option
    await user.keyboard('{Enter}')
    const albumsBtn = screen.getByRole('button', { name: 'Albums' })
    expect(albumsBtn).toBeInTheDocument()
    expect(albumsBtn).toHaveFocus()
    expect(screen.getByRole('button', { name: 'Photos' })).toHaveAttribute('aria-expanded', 'true')

    // Escape collapses and returns focus to collapsed switcher button
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('button', { name: 'Albums' })).not.toBeInTheDocument()
    const collapsedSwitcher = screen.getByRole('button', { name: 'View mode: Photos' })
    expect(collapsedSwitcher).toHaveAttribute('aria-expanded', 'false')
    expect(collapsedSwitcher).toHaveFocus()
  })

  it('expands and collapses breadcrumbs and switcher on mouse hover when hover is supported', async () => {
    const user = userEvent.setup()
    Object.defineProperty(window, 'matchMedia', {
      writable: true,
      value: vi.fn().mockReturnValue({
        matches: true,
        addEventListener: vi.fn(),
        removeEventListener: vi.fn()
      })
    })

    renderTopBar('image', 'holiday/2024/summer')

    const breadcrumbNav = screen.getByRole('navigation', { name: 'Breadcrumb' })
    await user.hover(breadcrumbNav.parentElement!)
    expect(screen.getByRole('button', { name: 'holiday' })).toBeInTheDocument()
    await user.unhover(breadcrumbNav.parentElement!)
    expect(screen.queryByRole('button', { name: 'holiday' })).not.toBeInTheDocument()

    const switcherBtn = screen.getByRole('button', { name: 'View mode: Photos' })
    await user.hover(switcherBtn.parentElement!)
    expect(screen.getByRole('button', { name: 'Shuffle' })).toBeInTheDocument()
    await user.unhover(switcherBtn.parentElement!)
    expect(screen.queryByRole('button', { name: 'Shuffle' })).not.toBeInTheDocument()
  })

  it('exposes aria-expanded on the desktop sidebar toggle', () => {
    loaderData = { data: new Album('image', generatePath('cats'), nestedImages) }
    const { rerender } = render(<TopBar onSidebarToggle={() => {}} isSidebarOpen={false} />)

    expect(screen.getByRole('button', { name: 'Open Sidebar' })).toHaveAttribute('aria-expanded', 'false')

    rerender(<TopBar onSidebarToggle={() => {}} isSidebarOpen={true} />)
    expect(screen.getByRole('button', { name: 'Close Sidebar' })).toHaveAttribute('aria-expanded', 'true')
  })

  it('marks mutually-collapsed TopBar islands inert when the sibling expands', async () => {
    const user = userEvent.setup()
    renderTopBar('image', 'holiday/2024/summer')

    const breadcrumbIsland = screen.getByRole('navigation', { name: 'Breadcrumb' }).parentElement!
    const switcherIsland = screen.getByRole('button', { name: 'View mode: Photos' }).parentElement!

    expect(breadcrumbIsland).not.toHaveAttribute('inert')
    expect(switcherIsland).not.toHaveAttribute('inert')

    // Expanding breadcrumbs marks the collapsed view-switcher island inert.
    await user.click(screen.getByRole('button', { name: 'Expand full path' }))
    expect(breadcrumbIsland).not.toHaveAttribute('inert')
    expect(switcherIsland).toHaveAttribute('inert')

    await user.keyboard('{Escape}')
    expect(switcherIsland).not.toHaveAttribute('inert')

    // Expanding the view switcher marks the collapsed breadcrumb island inert.
    await user.click(screen.getByRole('button', { name: 'View mode: Photos' }))
    expect(breadcrumbIsland).toHaveAttribute('inert')
    expect(switcherIsland).not.toHaveAttribute('inert')

    await user.keyboard('{Escape}')
    expect(breadcrumbIsland).not.toHaveAttribute('inert')
  })

  it('reveals a scroll-hidden TopBar on focusin and re-hides after focus leaves and user scrolls down again', () => {
    Object.defineProperty(window, 'scrollY', { writable: true, configurable: true, value: 0 })
    loaderData = { data: new Album('image', generatePath('cats'), nestedImages) }
    render(<TopBar onSidebarToggle={() => {}} isSidebarOpen={false} />)

    const header = screen.getByRole('banner')
    expect(header).not.toHaveClass('topbar-hidden')

    // Scroll down past threshold to hide TopBar.
    Object.defineProperty(window, 'scrollY', { writable: true, configurable: true, value: 120 })
    fireEvent.scroll(window)
    expect(header).toHaveClass('topbar-hidden')

    // Focusing a button inside TopBar immediately removes topbar-hidden.
    const sidebarBtn = screen.getByRole('button', { name: 'Open Sidebar' })
    const homeBtn = screen.getByRole('button', { name: 'Home' })
    fireEvent.focus(sidebarBtn)
    expect(header).not.toHaveClass('topbar-hidden')

    // Moving focus to another button inside TopBar does not flicker it closed.
    fireEvent.blur(sidebarBtn, { relatedTarget: homeBtn })
    fireEvent.focus(homeBtn)
    expect(header).not.toHaveClass('topbar-hidden')

    // Blurring out keeps TopBar visible until the user scrolls down again.
    fireEvent.blur(homeBtn, { relatedTarget: document.body })
    expect(header).not.toHaveClass('topbar-hidden')

    // Scrolling down again hides TopBar.
    Object.defineProperty(window, 'scrollY', { writable: true, configurable: true, value: 240 })
    fireEvent.scroll(window)
    expect(header).toHaveClass('topbar-hidden')
  })
})
