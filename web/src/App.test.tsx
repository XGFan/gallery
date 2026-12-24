import { cleanup, render, screen, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const { axiosGetMock, resp2ImageMock, shuffleMock } = vi.hoisted(() => ({
  axiosGetMock: vi.fn(),
  resp2ImageMock: vi.fn(),
  shuffleMock: vi.fn((images: Array<{ key: string }>) => images.reverse())
}))

vi.mock('axios', () => ({
  default: {
    get: axiosGetMock
  }
}))

vi.mock('react-router-dom', async () => {
  const React = await vi.importActual<typeof import('react')>('react')
  const LocationContext = React.createContext({ pathname: '', search: '' })
  const LoaderDataContext = React.createContext<unknown>(undefined)

  return {
    createBrowserRouter: (routes: Array<{ element: ReactNode; loader: (args: { request: { url: string }; params: Record<string, string> }) => Promise<unknown> }>) => ({ routes }),
    RouterProvider: ({ router }: { router: { routes: Array<{ element: ReactNode; loader: (args: { request: { url: string }; params: Record<string, string> }) => Promise<unknown> }> } }) => {
      const route = router.routes[0]
      const location = React.useMemo(() => ({
        pathname: window.location.pathname,
        search: window.location.search
      }), [])
      const [loaderData, setLoaderData] = React.useState<unknown>(undefined)

      React.useEffect(() => {
        let cancelled = false

        Promise.resolve(route.loader({
          request: { url: window.location.href },
          params: { '*': location.pathname.replace(/^\//, '') }
        })).then(data => {
          if (!cancelled) {
            setLoaderData(data)
          }
        })

        return () => {
          cancelled = true
        }
      }, [location.pathname, location.search, route])

      return (
        <LocationContext.Provider value={location}>
          <LoaderDataContext.Provider value={loaderData}>
            {loaderData ? route.element : null}
          </LoaderDataContext.Provider>
        </LocationContext.Provider>
      )
    },
    useLocation: () => React.useContext(LocationContext),
    useLoaderData: () => React.useContext(LoaderDataContext)
  }
})

vi.mock('./dto', async () => {
  const actual = await vi.importActual<typeof import('./dto')>('./dto')
  return {
    ...actual,
    resp2Image: resp2ImageMock,
    shuffle: shuffleMock
  }
})

vi.mock('./Viewer', async () => {
  const { useLoaderData, useLocation } = await import('react-router-dom')

  return {
    default: function MockViewer() {
      const loaderData = useLoaderData() as {
        module: string
        data: {
          mode: string
          path: { path: string }
          images: Array<{ key: string }>
          total: number
        }
      }
      const location = useLocation()

      return (
        <div>
          <div data-testid="module">{loaderData.module}</div>
          <div data-testid="mode">{loaderData.data.mode}</div>
          <div data-testid="path">{loaderData.data.path.path}</div>
          <div data-testid="total">{loaderData.data.total}</div>
          <div data-testid="image-keys">{loaderData.data.images.map(item => item.key).join(',')}</div>
          <div data-testid="location">{location.pathname + location.search}</div>
        </div>
      )
    }
  }
})

vi.mock('./layouts/RootLayout.tsx', () => ({
  default: ({ children }: { children: ReactNode }) => <div data-testid="root-layout">{children}</div>
}))

async function renderAt(url: string) {
  vi.resetModules()
  window.history.replaceState({}, '', url)
  const { default: App } = await import('./App')
  render(<App />)

  await waitFor(() => {
    expect(screen.getByTestId('module')).toHaveTextContent('viewer')
  })
}

describe('App route loader', () => {
  beforeEach(() => {
    axiosGetMock.mockReset()
    resp2ImageMock.mockReset()
    shuffleMock.mockClear()
    axiosGetMock.mockResolvedValue({ data: { ok: true } })
    vi.stubGlobal('Request', window.Request)
    vi.stubGlobal('AbortController', window.AbortController)
    vi.stubGlobal('AbortSignal', window.AbortSignal)
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    cleanup()
  })

  it('loads album mode from the album endpoint', async () => {
    resp2ImageMock.mockReturnValue([
      { key: 'album-1' },
      { key: 'album-2' }
    ])

    await renderAt('/summer/trip?mode=album')

    expect(axiosGetMock).toHaveBeenCalledWith('/api/album/summer/trip', {})
    expect(resp2ImageMock).toHaveBeenCalledWith({ ok: true }, 'album')
    expect(screen.getByTestId('mode')).toHaveTextContent('album')
    expect(screen.getByTestId('path')).toHaveTextContent('summer/trip')
    expect(screen.getByTestId('image-keys')).toHaveTextContent('album-1,album-2')
  })

  it('requests paginated /api/media with limit and offset in image mode', async () => {
    const pagePayload = {
      items: [{ type: 'image', name: 'media-1', path: 'summer/trip/media-1.jpg', width: 800, height: 600 }],
      total: 100000,
      offset: 0,
      limit: 30
    }
    axiosGetMock.mockResolvedValue({ data: pagePayload })
    resp2ImageMock.mockReturnValue([
      { key: 'media-1' }
    ])

    await renderAt('/summer/trip?mode=image')

    expect(axiosGetMock).toHaveBeenCalledWith('/api/media/summer/trip?limit=30&offset=0', {})
    expect(axiosGetMock).not.toHaveBeenCalledWith('/api/media/summer/trip', {})
    expect(axiosGetMock).not.toHaveBeenCalledWith('/api/image/summer/trip', {})
    expect(resp2ImageMock).toHaveBeenCalledWith(pagePayload, 'media')
    expect(screen.getByTestId('mode')).toHaveTextContent('image')
    expect(screen.getByTestId('total')).toHaveTextContent('100000')
    expect(screen.getByTestId('image-keys')).toHaveTextContent('media-1')
  })

  it('falls back to album mode for legacy explore links', async () => {
    resp2ImageMock.mockReturnValue([
      { key: 'album-1' }
    ])

    await renderAt('/?mode=explore')

    expect(axiosGetMock).toHaveBeenCalledWith('/api/album/', {})
    expect(resp2ImageMock).toHaveBeenCalledWith({ ok: true }, 'album')
    expect(screen.getByTestId('mode')).toHaveTextContent('album')
    expect(screen.getByTestId('image-keys')).toHaveTextContent('album-1')
  })

  it('falls back to album mode for unknown mode values', async () => {
    resp2ImageMock.mockReturnValue([
      { key: 'album-2' }
    ])

    await renderAt('/folders?mode=unknown')

    expect(axiosGetMock).toHaveBeenCalledWith('/api/album/folders', {})
    expect(resp2ImageMock).toHaveBeenCalledWith({ ok: true }, 'album')
    expect(screen.getByTestId('mode')).toHaveTextContent('album')
    expect(screen.getByTestId('image-keys')).toHaveTextContent('album-2')
  })

  it('requests bounded /api/random batch in random mode without client-side shuffle', async () => {
    const randomPayload = [
      { name: 'first', path: 'shuffle/me/first.jpg', parent: 'shuffle/me', width: 100, height: 100 },
      { name: 'second', path: 'shuffle/me/second.jpg', parent: 'shuffle/me', width: 100, height: 100 },
      { name: 'third', path: 'shuffle/me/third.jpg', parent: 'shuffle/me', width: 100, height: 100 }
    ]
    axiosGetMock.mockResolvedValue({ data: randomPayload })
    resp2ImageMock.mockReturnValue([
      { key: 'first' },
      { key: 'second' },
      { key: 'third' }
    ])

    await renderAt('/shuffle/me?mode=random')

    expect(axiosGetMock).toHaveBeenCalledWith('/api/random/shuffle/me?count=30&type=image', {})
    expect(axiosGetMock).not.toHaveBeenCalledWith('/api/image/shuffle/me', {})
    expect(resp2ImageMock).toHaveBeenCalledWith(randomPayload, 'random')
    expect(shuffleMock).not.toHaveBeenCalled()
    expect(screen.getByTestId('mode')).toHaveTextContent('random')
    expect(screen.getByTestId('location')).toHaveTextContent('/shuffle/me?mode=random')
    expect(screen.getByTestId('image-keys')).toHaveTextContent('first,second,third')
  })
})
