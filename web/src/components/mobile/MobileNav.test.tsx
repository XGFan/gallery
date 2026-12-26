import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ImgData, Mode } from '../../types'
import { Album, generatePath } from '../../dto'
import MobileNav from './MobileNav'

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

// A deeper child keeps isLeaf=false so all three modes are offered.
const deepImages: ImgData[] = [
  {
    key: 'cats/sub/deep/child.jpg',
    src: '/file/cats/sub/deep/child.jpg',
    imageType: 'image',
    name: 'child',
    width: 100,
    height: 100
  }
]

function renderNav(mode: Mode = 'image', path = 'cats/sub', images = deepImages) {
  loaderData = { data: new Album(mode, generatePath(path), images) }
  return render(<MobileNav onSidebarToggle={() => {}} />)
}

describe('MobileNav', () => {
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
  })

  it('switches mode with a single tap, keeping the current path', async () => {
    const user = userEvent.setup()
    renderNav('image')

    await user.click(screen.getByRole('button', { name: 'Albums' }))

    expect(mockNavigate).toHaveBeenCalledWith('/cats/sub?mode=album')
  })

  it('uses React Router navigation for shuffle in web mode', async () => {
    const user = userEvent.setup()
    localStorage.setItem('shuffle-open-mode', 'web')
    renderNav('image')

    await user.click(screen.getByRole('button', { name: 'Shuffle' }))

    expect(mockNavigate).toHaveBeenCalledWith('/cats/sub?mode=random')
  })

  it('hands shuffle off to tinyviewer when app mode is selected', async () => {
    const user = userEvent.setup()
    const location = { href: 'http://localhost/' } as Location
    localStorage.setItem('shuffle-open-mode', 'app')
    vi.spyOn(window, 'location', 'get').mockReturnValue(location)
    renderNav('image')

    await user.click(screen.getByRole('button', { name: 'Shuffle' }))

    expect(location.href).toBe('tinyviewer://cats/sub')
    expect(mockNavigate).not.toHaveBeenCalled()
  })

  it('opens the path sheet and jumps to an ancestor without horizontal scrolling', async () => {
    const user = userEvent.setup()
    renderNav('image')

    // No mode switcher hidden behind the title — the bar shows only nav.
    await user.click(screen.getByRole('button', { name: 'sub, show path' }))

    const sheet = screen.getByRole('dialog', { name: 'Path navigation' })
    // Full ancestry is a vertical list: Home / cats / sub.
    expect(within(sheet).getByRole('button', { name: 'Home' })).toBeInTheDocument()
    expect(within(sheet).getByRole('button', { name: 'sub' })).toHaveAttribute('aria-current', 'page')

    await user.click(within(sheet).getByRole('button', { name: 'cats' }))

    expect(mockNavigate).toHaveBeenCalledWith('/cats?mode=album')
  })

  it('collapses to Photos + Shuffle on a leaf folder', () => {
    // Flat children only => isLeaf=true => directory modes drop out.
    const flat: ImgData[] = [
      { key: 'cats/a.jpg', src: '/file/cats/a.jpg', imageType: 'image', name: 'a', width: 10, height: 10 }
    ]
    renderNav('image', 'cats', flat)

    expect(screen.getByRole('button', { name: 'Photos' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Shuffle' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Albums' })).not.toBeInTheDocument()
  })

  it('opens PathSheet as a native dialog, closes on cancel, and restores focus to Show path', async () => {
    const user = userEvent.setup()
    renderNav('image')

    const showPathBtn = screen.getByRole('button', { name: /show path/ })
    await user.click(showPathBtn)

    const sheet = screen.getByRole('dialog', { name: 'Path navigation' })
    expect(sheet.tagName).toBe('DIALOG')
    expect(sheet).toHaveAttribute('open')

    fireEvent(sheet, new Event('cancel', { cancelable: true }))
    expect(screen.queryByRole('dialog', { name: 'Path navigation' })).not.toBeInTheDocument()
    expect(showPathBtn).toHaveFocus()
  })

  it('exposes aria-expanded on the mobile sidebar toggle', () => {
    loaderData = { data: new Album('image', generatePath('cats/sub'), deepImages) }
    const { rerender } = render(<MobileNav isSidebarOpen={false} onSidebarToggle={() => {}} />)

    expect(screen.getByRole('button', { name: 'Open Sidebar' })).toHaveAttribute('aria-expanded', 'false')

    rerender(<MobileNav isSidebarOpen={true} onSidebarToggle={() => {}} />)
    expect(screen.getByRole('button', { name: 'Close Sidebar' })).toHaveAttribute('aria-expanded', 'true')
  })

  it('reveals scroll-hidden MobileTopBar and BottomTabBar on focusin until focus leaves and user scrolls down again', () => {
    Object.defineProperty(window, 'scrollY', { writable: true, configurable: true, value: 0 })
    renderNav('image')

    const header = screen.getByRole('banner')
    const tabbar = screen.getByRole('navigation', { name: 'View mode' })
    expect(header).not.toHaveClass('topbar-hidden')
    expect(tabbar).not.toHaveClass('bottombar-hidden')

    // Scroll down to hide both mobile bars.
    Object.defineProperty(window, 'scrollY', { writable: true, configurable: true, value: 200 })
    fireEvent.scroll(window)
    expect(header).toHaveClass('topbar-hidden')
    expect(tabbar).toHaveClass('bottombar-hidden')

    // Focusing a control inside MobileTopBar immediately reveals it.
    const sidebarBtn = screen.getByRole('button', { name: 'Open Sidebar' })
    const showPathBtn = screen.getByRole('button', { name: 'sub, show path' })
    fireEvent.focus(sidebarBtn)
    expect(header).not.toHaveClass('topbar-hidden')

    // Moving focus to another button inside MobileTopBar keeps it visible without flickering.
    fireEvent.blur(sidebarBtn, { relatedTarget: showPathBtn })
    fireEvent.focus(showPathBtn)
    expect(header).not.toHaveClass('topbar-hidden')

    // Focusing a tab inside BottomTabBar immediately reveals it.
    const albumsBtn = screen.getByRole('button', { name: 'Albums' })
    fireEvent.focus(albumsBtn)
    expect(tabbar).not.toHaveClass('bottombar-hidden')

    // Blur out of both bars; they remain visible until the user scrolls down again.
    fireEvent.blur(showPathBtn, { relatedTarget: document.body })
    fireEvent.blur(albumsBtn, { relatedTarget: document.body })
    expect(header).not.toHaveClass('topbar-hidden')
    expect(tabbar).not.toHaveClass('bottombar-hidden')

    // Scrolling down again re-hides both bars.
    Object.defineProperty(window, 'scrollY', { writable: true, configurable: true, value: 320 })
    fireEvent.scroll(window)
    expect(header).toHaveClass('topbar-hidden')
    expect(tabbar).toHaveClass('bottombar-hidden')
  })
})
