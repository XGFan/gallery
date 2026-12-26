import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import NavigationSidebar from './NavigationSidebar'

vi.mock('../FileTree', () => ({
  default: () => <div data-testid="file-tree">Mock FileTree</div>,
}))

describe('NavigationSidebar', () => {
  afterEach(() => {
    cleanup()
  })

  it('invokes the shuffle settings callback from the sidebar button and names the aside landmark', async () => {
    const user = userEvent.setup()
    const onOpenShuffleSettings = vi.fn()

    render(<NavigationSidebar onOpenShuffleSettings={onOpenShuffleSettings} />)

    const aside = screen.getByRole('complementary', { name: 'Library' })
    expect(aside).toBeInTheDocument()

    await user.click(screen.getByLabelText('Shuffle Settings'))

    expect(onOpenShuffleSettings).toHaveBeenCalledTimes(1)
    expect(screen.getByTestId('file-tree')).toBeInTheDocument()
  })

  it('links aria-labelledby to a caller-provided titleId', () => {
    render(<NavigationSidebar titleId="custom-sidebar-title" />)

    const aside = screen.getByRole('complementary', { name: 'Library' })
    expect(aside).toHaveAttribute('aria-labelledby', 'custom-sidebar-title')
    expect(screen.getByText('Library')).toHaveAttribute('id', 'custom-sidebar-title')
  })
})
