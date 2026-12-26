/**
 * @vitest-environment jsdom
 */
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ImgData, Mode } from './types'
import { Album, generatePath } from './dto'

const mockNavigate = vi.fn()
const axiosGetMock = vi.hoisted(() => vi.fn())
vi.mock('axios', () => ({ default: { get: axiosGetMock } }))
let loaderData: { data: Album }
let store: Record<string, string> = {}

vi.mock('react-router-dom', async () => {
  const React = await vi.importActual<typeof import('react')>('react')
  return {
    useLoaderData: () => loaderData,
    useNavigate: () => mockNavigate,
    useLocation: () => React.useMemo(() => ({ pathname: window.location.pathname, search: window.location.search }), [])
  }
})

vi.mock('react-gallery-grid', () => ({
  Gallery: ({ items, itemRenderer }: { items: ImgData[]; itemRenderer: (props: { item: ImgData; size: { width: number; height: number }; index: number }) => React.ReactNode }) => (
    <div data-testid="gallery">
      {items.map((item, index) => (
        <React.Fragment key={item.key}>
          {itemRenderer({ item, size: { width: 200, height: 200 }, index })}
        </React.Fragment>
      ))}
    </div>
  )
}))

vi.mock('react-infinite-scroll-component', () => ({
  default: ({ children, dataLength, hasMore, next, loader }: { children: React.ReactNode; dataLength: number; hasMore: boolean; next: () => void; loader: React.ReactNode }) => (
    <div data-testid="infinite-scroll" data-length={dataLength} data-has-more={hasMore}>
      {children}
      {hasMore && <button type="button" onClick={next}>Load More</button>}
      {hasMore && loader}
    </div>
  )
}))

vi.mock('yet-another-react-lightbox', () => ({
  default: ({ slides, index, open, close, on }: {
    slides: unknown[];
    index: number;
    open: boolean;
    close: () => void;
    on?: { exiting?: () => void; view?: (props: { index: number }) => void };
  }) => (
    <div data-testid="lightbox" data-open={open} data-index={index} data-slide-count={slides.length}>
      <button type="button" onClick={close} aria-label="Close lightbox">Close</button>
      <div data-testid="current-slide">{slides[index] ? JSON.stringify(slides[index]) : ''}</div>
      <button type="button" onClick={on?.exiting} aria-label="Exit fullscreen">Exit Fullscreen</button>
      <button type="button" onClick={() => on?.view?.({ index: index + 1 })} aria-label="Next slide">Next</button>
      <button type="button" onClick={() => on?.view?.({ index: Math.max(0, index - 1) })} aria-label="Prev slide">Prev</button>
      <button type="button" onClick={() => on?.view?.({ index: 18 })} aria-label="Jump slide 18">Jump 18</button>
      <button type="button" onClick={() => on?.view?.({ index: 19 })} aria-label="Jump slide 19">Jump 19</button>
      <button type="button" onClick={() => on?.view?.({ index: 20 })} aria-label="Jump slide 20">Jump 20</button>
      <button type="button" onClick={() => on?.view?.({ index: 21 })} aria-label="Jump slide 21">Jump 21</button>
      <button type="button" onClick={() => on?.view?.({ index: 0 })} aria-label="Jump slide 0">Jump 0</button>
    </div>
  ),
  createIcon: () => () => null,
  IconButton: ({ label, onClick }: { label: string; onClick: () => void }) => (
    <button type="button" onClick={onClick} aria-label={label}>{label}</button>
  ),
  useLightboxState: () => ({ currentSlide: null }),
  Fullscreen: vi.fn(),
  Slideshow: vi.fn(),
  Zoom: vi.fn(),
  Video: vi.fn()
}))

vi.mock('./components/VerticalPlayer', () => ({
  default: ({ items, initialIndex, onClose }: { items: ImgData[]; initialIndex: number; onClose: () => void }) => (
    <div data-testid="vertical-player" data-initial-index={initialIndex}>
      {items.map((item, i) => (
        <div key={item.key} data-testid={`slide-${i + 1}`}>{item.name}</div>
      ))}
      <button type="button" onClick={onClose} aria-label="Close player">Close</button>
    </div>
  )
}))

vi.mock('./components/ui/Modal', () => ({
  Modal: ({ isOpen, onClose, title, children }: { isOpen: boolean; onClose: () => void; title: string; children: React.ReactNode }) => (
    isOpen ? (
      <div role="dialog" aria-label={title}>
        <button type="button" onClick={onClose} aria-label="Close modal">Close</button>
        {children}
      </div>
    ) : null
  )
}))

vi.mock('./components/ui/Slider', () => ({
  Slider: ({ id, min, max, value, onChange }: { id?: string; min: number; max: number; value: number; onChange: (v: number) => void }) => (
    <input
      id={id}
      type="range"
      min={min}
      max={max}
      value={value}
      onChange={(e) => onChange(Number(e.target.value))}
      data-testid="columns-slider"
    />
  )
}))

vi.mock('./components/GalleryItem', () => ({
  GalleryItem: ({ item, onClick }: { item: ImgData; size: { width: number; height: number }; onClick: () => void }) => {
    const isVideo = item.imageType === 'video'
    const isPlayable = isVideo && item.playable !== false
    const ariaLabel = item.imageType === 'directory'
      ? `Open folder ${item.name}`
      : isVideo
        ? (isPlayable ? `Play video ${item.name}` : `View ${item.name}`)
        : `View image ${item.name}`
    return (
      <button
        type="button"
        data-testid={`gallery-item-${item.key}`}
        onClick={onClick}
        aria-label={ariaLabel}
      >
        {item.name}
      </button>
    )
  }
}))

vi.mock('./utils', async () => {
  const actual = await vi.importActual<typeof import('./utils')>('./utils')
  return {
    ...actual,
    getMixedMode: () => true
  }
})

import React from 'react'
import Viewer from './Viewer'

const defaultImages: ImgData[] = [
  { key: 'img1', src: '/file/img1.jpg', imageType: 'image', name: 'img1', width: 100, height: 100 },
  { key: 'img2', src: '/file/img2.jpg', imageType: 'image', name: 'img2', width: 100, height: 100 },
  { key: 'vid1', src: '/poster/vid1.mp4', videoSrc: '/video/vid1.mp4', imageType: 'video', name: 'vid1', width: 100, height: 100, playable: true },
  { key: 'vid2', src: '/poster/vid2.mp4', videoSrc: '/video/vid2.mp4', imageType: 'video', name: 'vid2', width: 100, height: 100, playable: true },
  { key: 'dir1', src: '/thumbnail/dir1', imageType: 'directory', name: 'dir1', width: 100, height: 100 }
]

const nonPlayableVideo: ImgData = { key: 'vid-bad', src: '/poster/vid-bad.mkv', videoSrc: '/video/vid-bad.mkv', imageType: 'video', name: 'vid-bad', width: 100, height: 100, playable: false }

const videosOnly: ImgData[] = [
  { key: 'vid1', src: '/poster/vid1.mp4', videoSrc: '/video/vid1.mp4', imageType: 'video', name: 'vid1', width: 100, height: 100, playable: true },
  { key: 'vid2', src: '/poster/vid2.mp4', videoSrc: '/video/vid2.mp4', imageType: 'video', name: 'vid2', width: 100, height: 100, playable: true },
]

function renderViewer(mode: Mode = 'image', images: ImgData[] = defaultImages, path = 'test') {
  loaderData = {
    data: new Album(mode, generatePath(path), images)
  }
  return render(<Viewer />)
}

describe('Viewer', () => {
  beforeEach(() => {
    store = {}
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
    mockNavigate.mockReset()
    vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  describe('columns localStorage fallback and persistence', () => {
    // jsdom window.innerWidth is 1024 -> calColumns(1024) === 3.
    it('defaults columns via calColumns when localStorage is empty', async () => {
      renderViewer()
      expect(localStorage.getItem('gallery-columns')).toBe('3')
    })

    it('falls back to default for values below 1', async () => {
      store['gallery-columns'] = '0'
      renderViewer()
      expect(localStorage.getItem('gallery-columns')).toBe('3')
    })

    it('falls back to default for non-numeric values', async () => {
      store['gallery-columns'] = 'invalid'
      renderViewer()
      expect(localStorage.getItem('gallery-columns')).toBe('3')
    })

    it('persists the column count to localStorage', async () => {
      store['gallery-columns'] = '2'
      renderViewer()
      expect(localStorage.getItem('gallery-columns')).toBe('2')
    })

    it('uses a valid column count from localStorage', async () => {
      store['gallery-columns'] = '4'
      renderViewer()
      expect(localStorage.getItem('gallery-columns')).toBe('4')
    })
  })

  describe('random-mode initialization', () => {
    it('initializes with index 0 and opens lightbox in random mode', async () => {
      renderViewer('random')

      const lightbox = screen.getByTestId('lightbox')
      expect(lightbox).toHaveAttribute('data-open', 'true')
      expect(lightbox).toHaveAttribute('data-index', '0')
    })

    it('does not open lightbox immediately in non-random modes', async () => {
      renderViewer('image')

      const lightbox = screen.getByTestId('lightbox')
      expect(lightbox).toHaveAttribute('data-open', 'false')
    })
  })

  describe('image-mode click branching', () => {
    it('opens lightbox when clicking image in image mode', async () => {
      const user = userEvent.setup()
      renderViewer('image')

      const imageItem = screen.getByTestId('gallery-item-img1')
      await user.click(imageItem)

      const lightbox = screen.getByTestId('lightbox')
      expect(lightbox).toHaveAttribute('data-open', 'true')
      expect(screen.queryByTestId('vertical-player')).not.toBeInTheDocument()
    })

    it('opens vertical player when clicking playable video in image mode', async () => {
      const user = userEvent.setup()
      renderViewer('image', videosOnly)

      const videoItem = screen.getByTestId('gallery-item-vid1')
      await user.click(videoItem)

      expect(screen.getByTestId('vertical-player')).toBeInTheDocument()
      expect(screen.getByTestId('vertical-player')).toHaveAttribute('data-initial-index', '0')

      const lightbox = screen.getByTestId('lightbox')
      expect(lightbox).toHaveAttribute('data-open', 'false')
    })

    it('opens vertical player for non-playable video in image mode (player shows fallback)', async () => {
      const user = userEvent.setup()
      renderViewer('image', [nonPlayableVideo])

      const videoItem = screen.getByTestId('gallery-item-vid-bad')
      await user.click(videoItem)

      expect(screen.getByTestId('vertical-player')).toBeInTheDocument()
      const lightbox = screen.getByTestId('lightbox')
      expect(lightbox).toHaveAttribute('data-open', 'false')
    })
  })

  describe('album-mode click behavior', () => {
    it('navigates to image mode when clicking item in album mode', async () => {
      const user = userEvent.setup()
      renderViewer('album')

      const imageItem = screen.getByTestId('gallery-item-img1')
      await user.click(imageItem)

      expect(mockNavigate).toHaveBeenCalledWith('/img1?mode=image')
    })
  })

  describe('close side effects', () => {
    it('resets index, activePlayer, and entryKey when closing lightbox', async () => {
      const user = userEvent.setup()
      renderViewer('image')

      const imageItem = screen.getByTestId('gallery-item-img1')
      await user.click(imageItem)

      const lightbox = screen.getByTestId('lightbox')
      expect(lightbox).toHaveAttribute('data-open', 'true')
      expect(lightbox).toHaveAttribute('data-index', '0')

      await user.click(screen.getByRole('button', { name: 'Close lightbox' }))

      expect(lightbox).toHaveAttribute('data-open', 'false')
      const secondImage = screen.getByTestId('gallery-item-img2')
      await user.click(secondImage)
      expect(lightbox).toHaveAttribute('data-open', 'true')
    })

    it('resets index, activePlayer, and entryKey when closing vertical player', async () => {
      const user = userEvent.setup()
      renderViewer('image', videosOnly)

      const videoItem = screen.getByTestId('gallery-item-vid1')
      await user.click(videoItem)

      expect(screen.getByTestId('vertical-player')).toBeInTheDocument()

      await user.click(screen.getByRole('button', { name: 'Close player' }))

      expect(screen.queryByTestId('vertical-player')).not.toBeInTheDocument()

      const secondVideo = screen.getByTestId('gallery-item-vid2')
      await user.click(secondVideo)
      expect(screen.getByTestId('vertical-player')).toBeInTheDocument()
      expect(screen.getByTestId('vertical-player')).toHaveAttribute('data-initial-index', '1')
    })
  })

  describe('counter behavior', () => {
    it('shows counter with correct counts', async () => {
      renderViewer('image')

      expect(screen.getByRole('button', { name: '5 / 5, open settings' })).toHaveTextContent('5 / 5')
    })

    it('counter is initially visible with opacity-100 class', async () => {
      renderViewer('image')

      const counterButton = screen.getByRole('button', { name: '5 / 5, open settings' })
      expect(counterButton).toHaveClass('opacity-100')
    })

    it('opens config modal when clicking counter', async () => {
      const user = userEvent.setup()
      renderViewer('image')

      await user.click(screen.getByRole('button', { name: '5 / 5, open settings' }))

      expect(screen.getByRole('dialog', { name: 'Settings' })).toBeInTheDocument()
    })

    it('reveals floating counter on keyboard focus-visible', () => {
      renderViewer('image')

      const counterButton = screen.getByRole('button', { name: /open settings/ })
      expect(counterButton).toHaveClass('focus-visible:opacity-100', 'focus-visible:pointer-events-auto')
    })
  })

  describe('config modal columns persistence', () => {
    it('associates the Columns label with the Slider input', async () => {
      const user = userEvent.setup()
      store['gallery-columns'] = '3'
      renderViewer()

      await user.click(screen.getByRole('button', { name: /open settings/ }))

      const slider = screen.getByLabelText('Columns')
      expect(slider).toHaveAttribute('type', 'range')
      expect(slider).toHaveValue('3')
    })
    it('persists column changes to localStorage via slider', async () => {
      const user = userEvent.setup()
      store['gallery-columns'] = '2'
      renderViewer()

      await user.click(screen.getByRole('button', { name: '5 / 5, open settings' }))

      const slider = screen.getByTestId('columns-slider')
      expect(slider).toHaveValue('2')

      fireEvent.change(slider, { target: { value: '4' } })

      expect(localStorage.getItem('gallery-columns')).toBe('4')
    })

    it('slider shows the current column count', async () => {
      const user = userEvent.setup()
      store['gallery-columns'] = '5'
      renderViewer()

      await user.click(screen.getByRole('button', { name: '5 / 5, open settings' }))

      const slider = screen.getByTestId('columns-slider')
      expect(slider).toHaveValue('5')
    })
  })

  describe('random mode exiting behavior', () => {
    it('renders with lightbox open in random mode', async () => {
      renderViewer('random')

      const lightbox = screen.getByTestId('lightbox')
      expect(lightbox).toHaveAttribute('data-open', 'true')
      expect(lightbox).toHaveAttribute('data-index', '0')
    })

    it('exits fullscreen and navigates back on exiting callback', async () => {
      const user = userEvent.setup()
      renderViewer('random')

      await user.click(screen.getByRole('button', { name: 'Exit fullscreen' }))
      expect(mockNavigate).toHaveBeenCalledWith(-1)
    })
  })

  describe('random mode streaming and prefetching', () => {
    const makeRandomBatch = (prefix: string, count: number): ImgData[] =>
      Array.from({ length: count }, (_, i) => ({
        key: `${prefix}/img-${i}.jpg`,
        src: `/file/${prefix}/img-${i}.jpg`,
        imageType: 'image',
        name: `img-${i}.jpg`,
        width: 800,
        height: 600
      }))

    const makeRandomApiNodes = (prefix: string, count: number) =>
      Array.from({ length: count }, (_, i) => ({
        name: `img-${i}.jpg`,
        path: `${prefix}/img-${i}.jpg`,
        parent: prefix,
        width: 800,
        height: 600
      }))

    it('does not prefetch while more than 10 slides remain, and prefetches once within 10 slides without resetting index', async () => {
      const user = userEvent.setup()
      axiosGetMock.mockReset().mockResolvedValue({ data: makeRandomApiNodes('batch2', 30) })
      renderViewer('random', makeRandomBatch('batch1', 30), 'my dir')

      const lightbox = screen.getByTestId('lightbox')
      expect(lightbox).toHaveAttribute('data-slide-count', '30')
      expect(lightbox).toHaveAttribute('data-index', '0')

      await user.click(screen.getByRole('button', { name: 'Jump slide 18' }))
      expect(lightbox).toHaveAttribute('data-index', '18')
      expect(axiosGetMock).not.toHaveBeenCalled()

      await user.click(screen.getByRole('button', { name: 'Jump slide 19' }))
      await waitFor(() => expect(lightbox).toHaveAttribute('data-slide-count', '60'))
      expect(axiosGetMock).toHaveBeenCalledTimes(1)
      expect(axiosGetMock.mock.calls[0][0]).toBe('/api/random/my%20dir?count=30')
      expect(lightbox).toHaveAttribute('data-index', '19')

      // Backward navigation through already fetched slides works without re-fetching
      await user.click(screen.getByRole('button', { name: 'Prev slide' }))
      expect(lightbox).toHaveAttribute('data-index', '18')
      expect(axiosGetMock).toHaveBeenCalledTimes(1)
    })

    it('prevents concurrent random prefetch requests during rapid swipes', async () => {
      const user = userEvent.setup()
      let resolveBatch!: (value: unknown) => void
      axiosGetMock.mockReset().mockReturnValue(new Promise(resolve => { resolveBatch = resolve }))
      renderViewer('random', makeRandomBatch('batch1', 30), 'album')

      await user.click(screen.getByRole('button', { name: 'Jump slide 19' }))
      await user.click(screen.getByRole('button', { name: 'Jump slide 20' }))
      await user.click(screen.getByRole('button', { name: 'Jump slide 21' }))

      expect(axiosGetMock).toHaveBeenCalledTimes(1)
      const lightbox = screen.getByTestId('lightbox')
      expect(lightbox).toHaveAttribute('data-index', '21')

      resolveBatch({ data: makeRandomApiNodes('batch2', 30) })
      await waitFor(() => expect(lightbox).toHaveAttribute('data-slide-count', '60'))
      expect(lightbox).toHaveAttribute('data-index', '21')
    })

    it('aborts an in-flight random prefetch on unmount or route change', async () => {
      const user = userEvent.setup()
      let resolveOld!: (value: unknown) => void
      axiosGetMock.mockReset().mockReturnValue(new Promise(resolve => { resolveOld = resolve }))
      const { unmount } = renderViewer('random', makeRandomBatch('batch1', 30), 'old-dir')

      await user.click(screen.getByRole('button', { name: 'Jump slide 19' }))
      expect(axiosGetMock).toHaveBeenCalledTimes(1)
      const signal = axiosGetMock.mock.calls[0][1].signal as AbortSignal
      expect(signal.aborted).toBe(false)

      unmount()
      expect(signal.aborted).toBe(true)
      resolveOld({ data: makeRandomApiNodes('late', 30) })
    })

    it('marks stream exhausted on empty initial batch and issues no prefetch requests', async () => {
      const user = userEvent.setup()
      axiosGetMock.mockReset()
      renderViewer('random', [], 'empty-dir')

      await user.click(screen.getByRole('button', { name: 'Jump slide 0' }))
      expect(axiosGetMock).not.toHaveBeenCalled()
    })

    it('marks stream exhausted on empty prefetch response and stops further fetches', async () => {
      const user = userEvent.setup()
      axiosGetMock.mockReset().mockResolvedValue({ data: [] })
      renderViewer('random', makeRandomBatch('batch1', 30), 'shrunk-dir')

      await user.click(screen.getByRole('button', { name: 'Jump slide 19' }))
      await waitFor(() => expect(axiosGetMock).toHaveBeenCalledTimes(1))

      await user.click(screen.getByRole('button', { name: 'Jump slide 20' }))
      await user.click(screen.getByRole('button', { name: 'Jump slide 21' }))
      expect(axiosGetMock).toHaveBeenCalledTimes(1)
    })

    it('recovers from transient prefetch errors and retries on subsequent slide navigation', async () => {
      const user = userEvent.setup()
      axiosGetMock.mockReset()
        .mockRejectedValueOnce(new Error('network down'))
        .mockResolvedValueOnce({ data: makeRandomApiNodes('retry-batch', 30) })
      renderViewer('random', makeRandomBatch('batch1', 30), 'flaky-dir')

      const lightbox = screen.getByTestId('lightbox')
      await user.click(screen.getByRole('button', { name: 'Jump slide 19' }))
      await waitFor(() => expect(axiosGetMock).toHaveBeenCalledTimes(1))
      expect(lightbox).toHaveAttribute('data-slide-count', '30')

      await user.click(screen.getByRole('button', { name: 'Jump slide 20' }))
      await waitFor(() => expect(lightbox).toHaveAttribute('data-slide-count', '60'))
      expect(axiosGetMock).toHaveBeenCalledTimes(2)
      expect(lightbox).toHaveAttribute('data-index', '20')
    })
  })

  describe('infinite scroll', () => {
    it('renders with correct data length and hasMore', async () => {
      const manyImages: ImgData[] = Array.from({ length: 50 }, (_, i) => ({
        key: `img-${i}`,
        src: `/file/img-${i}.jpg`,
        imageType: 'image',
        name: `img-${i}`,
        width: 100,
        height: 100
      }))

      renderViewer('album', manyImages)

      const scrollContainer = screen.getByTestId('infinite-scroll')
      expect(scrollContainer).toHaveAttribute('data-length', '30')
      expect(scrollContainer).toHaveAttribute('data-has-more', 'true')
    })

    it('shows load more button when hasMore is true', async () => {
      const manyImages: ImgData[] = Array.from({ length: 50 }, (_, i) => ({
        key: `img-${i}`,
        src: `/file/img-${i}.jpg`,
        imageType: 'image',
        name: `img-${i}`,
        width: 100,
        height: 100
      }))

      renderViewer('album', manyImages)

      expect(screen.getByText('Load More')).toBeInTheDocument()
    })

    it('does not show load more button when all items loaded', async () => {
      renderViewer('image', defaultImages.slice(0, 2))

      expect(screen.queryByText('Load More')).not.toBeInTheDocument()
    })

    const page = (from: number, count: number) => Array.from({ length: count }, (_, i) => ({
      type: 'image', name: `img-${from + i}`, path: `dir/img-${from + i}.jpg`, width: 100, height: 100
    }))
    const firstPage = (path = 'my dir', total = 5) => {
      loaderData = { data: new Album('image', generatePath(path), defaultImages.slice(0, 2), total) }
    }

    it('appends the next media page from the server', async () => {
      firstPage()
      axiosGetMock.mockReset().mockResolvedValue({ data: { items: page(2, 3), total: 5 } })
      render(<Viewer />)
      expect(screen.getByText('2 / 5')).toBeInTheDocument()

      await userEvent.click(screen.getByText('Load More'))

      expect(await screen.findByText('5 / 5')).toBeInTheDocument()
      expect(axiosGetMock).toHaveBeenCalledTimes(1)
      expect(axiosGetMock.mock.calls[0][0]).toBe('/api/media/my%20dir?limit=300&offset=2')
      expect(screen.getByTestId('infinite-scroll')).toHaveAttribute('data-has-more', 'false')
    })

    it('offers a retry after a failed page and continues from the same offset', async () => {
      firstPage()
      axiosGetMock.mockReset()
        .mockRejectedValueOnce(new Error('network'))
        .mockResolvedValueOnce({ data: { items: page(2, 3), total: 5 } })
      render(<Viewer />)

      await userEvent.click(screen.getByText('Load More'))
      await userEvent.click(await screen.findByRole('button', { name: 'Failed to load. Retry' }))

      expect(await screen.findByText('5 / 5')).toBeInTheDocument()
      expect(axiosGetMock.mock.calls[1][0]).toBe(axiosGetMock.mock.calls[0][0])
    })

    it('stops when the folder shrank and the next page is empty', async () => {
      firstPage()
      axiosGetMock.mockReset().mockResolvedValue({ data: { items: [], total: 5 } })
      render(<Viewer />)
      await userEvent.click(screen.getByText('Load More'))
      expect(await screen.findByText('2 / 2')).toBeInTheDocument()
    })

    it('drops a pending page when another folder opens', async () => {
      firstPage('old')
      let resolveOld!: (value: unknown) => void
      axiosGetMock.mockReset().mockReturnValue(new Promise(resolve => { resolveOld = resolve }))
      const { rerender } = render(<Viewer />)
      await userEvent.click(screen.getByText('Load More'))

      firstPage('new', 9)
      rerender(<Viewer />)
      resolveOld({ data: { items: page(2, 3), total: 5 } })

      await waitFor(() => expect(axiosGetMock.mock.calls[0][1].signal.aborted).toBe(true))
      expect(screen.getByText('2 / 9')).toBeInTheDocument()
    })
  })
})
