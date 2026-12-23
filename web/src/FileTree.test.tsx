import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import axios from 'axios'
import FileTree from './FileTree'
import { Album, generatePath } from './dto'
import type { AppCtx } from './types'

const mockUseLoaderData = vi.fn<() => AppCtx<Album>>()
const mockNavigate = vi.fn()

vi.mock('axios', () => ({
  default: {
    get: vi.fn(),
  },
}))

vi.mock('react-router-dom', async () => {
  const actual = await vi.importActual<typeof import('react-router-dom')>('react-router-dom')
  return {
    ...actual,
    useLoaderData: () => mockUseLoaderData(),
    useNavigate: () => mockNavigate,
  }
})

const mockedAxiosGet = vi.mocked(axios.get)

function renderFileTree(path: string, treeData: object) {
  mockUseLoaderData.mockReturnValue({
    module: 'test',
    data: new Album('album', generatePath(path), []),
  })
  mockedAxiosGet.mockResolvedValueOnce({ data: treeData })

  render(<FileTree />)
}

describe('FileTree', () => {
  beforeEach(() => {
    mockNavigate.mockReset()
    mockUseLoaderData.mockReset()
    mockedAxiosGet.mockReset()
    vi.spyOn(console, 'log').mockImplementation(() => {})
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('builds tree data, expands required ancestors, and lets selected folders collapse locally', async () => {
    const user = userEvent.setup()

    renderFileTree('photos 2024/trip shots/selected child', {
      'photos 2024': {
        'trip shots': {
          'selected child': {
            'frame 1.png': null,
          },
          'trip cover.jpg': null,
        },
        'city nights': {
          'neon sign.png': null,
        },
      },
    })

    await waitFor(() => {
      expect(screen.getByText('frame 1.png')).toBeInTheDocument()
    })

    expect(screen.getByText('photos 2024')).toBeInTheDocument()
    expect(screen.getByText('trip shots')).toBeInTheDocument()
    expect(screen.getByText('city nights')).toBeInTheDocument()

    await user.click(screen.getByText('selected child'))

    expect(mockNavigate).not.toHaveBeenCalled()
    expect(screen.queryByText('frame 1.png')).not.toBeInTheDocument()
    expect(screen.getByText('trip shots')).toBeInTheDocument()
    expect(screen.getByText('city nights')).toBeInTheDocument()

    await user.click(screen.getByText('selected child'))

    expect(screen.getByText('frame 1.png')).toBeInTheDocument()
  })

  it('navigates leaf nodes to image mode with encoded tree keys', async () => {
    const user = userEvent.setup()

    renderFileTree('photos 2024/trip shots', {
      'photos 2024': {
        'trip shots': {
          'beach day.jpg': null,
        },
      },
    })

    await waitFor(() => {
      expect(screen.getByText('beach day.jpg')).toBeInTheDocument()
    })

    await user.click(screen.getByText('beach day.jpg'))

    expect(mockNavigate).toHaveBeenCalledWith('/photos%202024/trip%20shots/beach%20day.jpg?mode=image')
  })

  it('navigates other non-leaf folders to album mode', async () => {
    const user = userEvent.setup()

    renderFileTree('photos 2024/trip shots', {
      'photos 2024': {
        'trip shots': {
          'beach day.jpg': null,
        },
        'city nights': {
          'neon sign.png': null,
        },
      },
    })

    await waitFor(() => {
      expect(screen.getByText('city nights')).toBeInTheDocument()
    })

    await user.click(screen.getByText('city nights'))

    expect(mockNavigate).toHaveBeenCalledWith('/photos%202024/city%20nights?mode=album')
  })

  it('exposes Library folders tree semantics and persists keyboard collapse of required ancestors', async () => {
    const user = userEvent.setup()

    renderFileTree('photos 2024/trip shots/selected child', {
      'photos 2024': {
        'trip shots': {
          'selected child': {
            'frame 1.png': null,
          },
          'trip cover.jpg': null,
        },
        'city nights': {
          'neon sign.png': null,
        },
      },
    })

    await waitFor(() => {
      expect(screen.getByRole('tree', { name: 'Library folders' })).toBeInTheDocument()
    })

    const selectedChild = screen.getByRole('treeitem', { name: 'selected child' })
    const tripShots = screen.getByRole('treeitem', { name: 'trip shots' })
    const photos2024 = screen.getByRole('treeitem', { name: 'photos 2024' })

    expect(selectedChild).toHaveAttribute('aria-selected', 'true')
    expect(selectedChild).toHaveAttribute('tabindex', '0')
    expect(tripShots).toHaveAttribute('aria-expanded', 'true')
    expect(tripShots).toHaveAttribute('tabindex', '-1')

    // Focus starts on selected child; move up to required ancestor 'trip shots'
    selectedChild.focus()
    await user.keyboard('{ArrowUp}')
    expect(tripShots).toHaveFocus()
    expect(mockNavigate).not.toHaveBeenCalled()

    // Collapse required ancestor 'trip shots' via ArrowLeft; must stay collapsed
    await user.keyboard('{ArrowLeft}')
    expect(tripShots).toHaveAttribute('aria-expanded', 'false')
    expect(tripShots).toHaveFocus()
    expect(screen.queryByRole('treeitem', { name: 'selected child' })).not.toBeInTheDocument()
    expect(mockNavigate).not.toHaveBeenCalled()

    // Re-expand 'trip shots' via ArrowRight
    await user.keyboard('{ArrowRight}')
    expect(tripShots).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByRole('treeitem', { name: 'selected child' })).toBeInTheDocument()

    // Collapse root required ancestor 'photos 2024' as well
    await user.keyboard('{ArrowUp}')
    expect(photos2024).toHaveFocus()
    await user.keyboard('{ArrowLeft}')
    expect(photos2024).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByRole('treeitem', { name: 'trip shots' })).not.toBeInTheDocument()
    expect(mockNavigate).not.toHaveBeenCalled()
  })

  it('activates folders and leaves with Enter and Space without navigating on arrow keys', async () => {
    const user = userEvent.setup()

    renderFileTree('photos 2024/trip shots', {
      'photos 2024': {
        'trip shots': {
          'beach day.jpg': null,
        },
        'city nights': {
          'neon sign.png': null,
        },
      },
    })

    await waitFor(() => {
      expect(screen.getByRole('treeitem', { name: 'beach day.jpg' })).toBeInTheDocument()
    })

    const tripShots = screen.getByRole('treeitem', { name: 'trip shots' })
    const beachDay = screen.getByRole('treeitem', { name: 'beach day.jpg' })
    const cityNights = screen.getByRole('treeitem', { name: 'city nights' })

    tripShots.focus()
    await user.keyboard('{ArrowDown}')
    expect(beachDay).toHaveFocus()
    expect(mockNavigate).not.toHaveBeenCalled()

    // Space activates leaf node
    await user.keyboard(' ')
    expect(mockNavigate).toHaveBeenCalledWith('/photos%202024/trip%20shots/beach%20day.jpg?mode=image')

    // ArrowDown moves to unselected folder 'city nights'; Enter opens album mode
    await user.keyboard('{ArrowDown}')
    expect(cityNights).toHaveFocus()
    await user.keyboard('{Enter}')
    expect(mockNavigate).toHaveBeenCalledWith('/photos%202024/city%20nights?mode=album')
  })
})
