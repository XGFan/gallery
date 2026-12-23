import { useState } from 'react'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Tree, type TreeNode } from './Tree'

const SAMPLE_TREE: TreeNode[] = [
  {
    key: 'photos',
    title: 'Photos',
    children: [
      {
        key: 'photos/2024',
        title: '2024',
        children: [
          { key: 'photos/2024/beach.jpg', title: 'beach.jpg', isLeaf: true },
          { key: 'photos/2024/sunset.jpg', title: 'sunset.jpg', isLeaf: true },
        ],
      },
      {
        key: 'photos/2025',
        title: '2025',
        children: [
          { key: 'photos/2025/snow.jpg', title: 'snow.jpg', isLeaf: true },
        ],
      },
    ],
  },
  {
    key: 'videos',
    title: 'Videos',
    children: [
      { key: 'videos/clip.mp4', title: 'clip.mp4', isLeaf: true },
    ],
  },
  {
    key: 'readme.txt',
    title: 'readme.txt',
    isLeaf: true,
  },
]

function ControlledTree({
  initialExpanded = [],
  selectedKeys = [],
  onSelect,
}: {
  initialExpanded?: string[]
  selectedKeys?: string[]
  onSelect?: (key: React.Key, node: TreeNode) => void
}) {
  const [expandedKeys, setExpandedKeys] = useState<React.Key[]>(initialExpanded)

  return (
    <Tree
      ariaLabel="Media tree"
      treeData={SAMPLE_TREE}
      expandedKeys={expandedKeys}
      selectedKeys={selectedKeys}
      onExpand={setExpandedKeys}
      onSelect={onSelect}
    />
  )
}

describe('Tree', () => {
  afterEach(() => {
    cleanup()
  })

  it('renders WAI-ARIA tree roles, hierarchy attributes, labelledby names, and hidden icons', () => {
    render(
      <Tree
        ariaLabel="Library folders"
        treeData={SAMPLE_TREE}
        expandedKeys={['photos', 'photos/2024']}
        selectedKeys={['photos/2024']}
      />
    )

    const tree = screen.getByRole('tree', { name: 'Library folders' })
    expect(tree).toBeInTheDocument()

    const photosItem = screen.getByRole('treeitem', { name: 'Photos' })
    expect(photosItem).toHaveAttribute('aria-expanded', 'true')
    expect(photosItem).toHaveAttribute('aria-selected', 'false')
    expect(photosItem).toHaveAttribute('aria-level', '1')
    expect(photosItem).toHaveAttribute('aria-setsize', '3')
    expect(photosItem).toHaveAttribute('aria-posinset', '1')

    const labelId = photosItem.getAttribute('aria-labelledby')
    expect(labelId).toBeTruthy()
    expect(document.getElementById(labelId!)).toHaveTextContent('Photos')

    const folder2024 = screen.getByRole('treeitem', { name: '2024' })
    expect(folder2024).toHaveAttribute('aria-expanded', 'true')
    expect(folder2024).toHaveAttribute('aria-selected', 'true')
    expect(folder2024).toHaveAttribute('aria-level', '2')
    expect(folder2024).toHaveAttribute('aria-setsize', '2')
    expect(folder2024).toHaveAttribute('aria-posinset', '1')

    const beachLeaf = screen.getByRole('treeitem', { name: 'beach.jpg' })
    expect(beachLeaf).not.toHaveAttribute('aria-expanded')
    expect(beachLeaf).toHaveAttribute('aria-selected', 'false')
    expect(beachLeaf).toHaveAttribute('aria-level', '3')
    expect(beachLeaf).toHaveAttribute('aria-setsize', '2')
    expect(beachLeaf).toHaveAttribute('aria-posinset', '1')

    const videosItem = screen.getByRole('treeitem', { name: 'Videos' })
    expect(videosItem).toHaveAttribute('aria-expanded', 'false')
    expect(videosItem).toHaveAttribute('aria-level', '1')
    expect(videosItem).toHaveAttribute('aria-setsize', '3')
    expect(videosItem).toHaveAttribute('aria-posinset', '2')

    const groups = screen.getAllByRole('group')
    expect(groups).toHaveLength(2)

    const icons = tree.querySelectorAll('svg')
    expect(icons.length).toBeGreaterThan(0)
    icons.forEach((svg) => {
      expect(svg).toHaveAttribute('aria-hidden', 'true')
    })
  })

  it('maintains roving tabIndex with fallback to selected key, first root, and empty tree', () => {
    const { rerender } = render(
      <Tree
        ariaLabel="Empty tree"
        treeData={[]}
        selectedKeys={['missing']}
      />
    )

    expect(screen.getByRole('tree', { name: 'Empty tree' })).toBeInTheDocument()
    expect(screen.queryAllByRole('treeitem')).toHaveLength(0)

    rerender(
      <Tree
        ariaLabel="Populated tree"
        treeData={SAMPLE_TREE}
        expandedKeys={['photos']}
        selectedKeys={['non-existent']}
      />
    )

    const itemsWithMissingSelection = screen.getAllByRole('treeitem')
    expect(itemsWithMissingSelection.filter((el) => el.tabIndex === 0)).toHaveLength(1)
    expect(screen.getByRole('treeitem', { name: 'Photos' })).toHaveAttribute('tabindex', '0')

    rerender(
      <Tree
        ariaLabel="Populated tree"
        treeData={SAMPLE_TREE}
        expandedKeys={['photos']}
        selectedKeys={['photos/2025']}
      />
    )

    const itemsWithVisibleSelection = screen.getAllByRole('treeitem')
    expect(itemsWithVisibleSelection.filter((el) => el.tabIndex === 0)).toHaveLength(1)
    expect(screen.getByRole('treeitem', { name: '2025' })).toHaveAttribute('tabindex', '0')
    expect(screen.getByRole('treeitem', { name: 'Photos' })).toHaveAttribute('tabindex', '-1')
  })

  it('supports ArrowDown, ArrowUp, Home, End, ArrowRight, ArrowLeft, Enter, and Space navigation', async () => {
    const user = userEvent.setup()
    const onSelect = vi.fn()

    render(<ControlledTree onSelect={onSelect} />)

    const photos = screen.getByRole('treeitem', { name: 'Photos' })
    const videos = screen.getByRole('treeitem', { name: 'Videos' })
    const readme = screen.getByRole('treeitem', { name: 'readme.txt' })

    photos.focus()
    expect(photos).toHaveFocus()
    expect(photos).toHaveAttribute('aria-expanded', 'false')

    // ArrowDown moves to Videos without firing onSelect
    await user.keyboard('{ArrowDown}')
    expect(videos).toHaveFocus()
    expect(videos).toHaveAttribute('tabindex', '0')
    expect(photos).toHaveAttribute('tabindex', '-1')
    expect(onSelect).not.toHaveBeenCalled()

    // End jumps to last visible node
    await user.keyboard('{End}')
    expect(readme).toHaveFocus()

    // Home jumps to first visible node
    await user.keyboard('{Home}')
    expect(photos).toHaveFocus()

    // ArrowRight expands collapsed folder and keeps focus on it
    await user.keyboard('{ArrowRight}')
    expect(photos).toHaveAttribute('aria-expanded', 'true')
    expect(photos).toHaveFocus()
    expect(onSelect).not.toHaveBeenCalled()

    // Second ArrowRight moves focus to first child
    await user.keyboard('{ArrowRight}')
    const folder2024 = screen.getByRole('treeitem', { name: '2024' })
    expect(folder2024).toHaveFocus()

    // Expand 2024 and enter first leaf
    await user.keyboard('{ArrowRight}')
    expect(folder2024).toHaveAttribute('aria-expanded', 'true')
    await user.keyboard('{ArrowRight}')
    const beach = screen.getByRole('treeitem', { name: 'beach.jpg' })
    expect(beach).toHaveFocus()

    // Enter selects the focused leaf
    await user.keyboard('{Enter}')
    expect(onSelect).toHaveBeenCalledTimes(1)
    expect(onSelect).toHaveBeenLastCalledWith('photos/2024/beach.jpg', expect.objectContaining({ key: 'photos/2024/beach.jpg' }))

    // ArrowLeft on leaf moves focus to parent folder 2024
    await user.keyboard('{ArrowLeft}')
    expect(folder2024).toHaveFocus()

    // Space selects the focused folder
    await user.keyboard(' ')
    expect(onSelect).toHaveBeenCalledTimes(2)
    expect(onSelect).toHaveBeenLastCalledWith('photos/2024', expect.objectContaining({ key: 'photos/2024' }))

    // ArrowLeft on expanded folder collapses it and keeps focus
    await user.keyboard('{ArrowLeft}')
    expect(folder2024).toHaveAttribute('aria-expanded', 'false')
    expect(folder2024).toHaveFocus()
    expect(screen.queryByRole('treeitem', { name: 'beach.jpg' })).not.toBeInTheDocument()

    // ArrowLeft on collapsed folder moves focus to parent Photos
    await user.keyboard('{ArrowLeft}')
    expect(photos).toHaveFocus()

    // ArrowUp at top stays at Photos
    await user.keyboard('{ArrowUp}')
    expect(photos).toHaveFocus()
  })

  it('moves tabIndex and focus to the collapsed ancestor when an ancestor of the focused node collapses', () => {
    const { rerender } = render(
      <Tree
        ariaLabel="Media tree"
        treeData={SAMPLE_TREE}
        expandedKeys={['photos', 'photos/2024']}
        selectedKeys={['photos/2024/beach.jpg']}
      />
    )

    const beach = screen.getByRole('treeitem', { name: 'beach.jpg' })
    beach.focus()
    expect(beach).toHaveFocus()
    expect(beach).toHaveAttribute('tabindex', '0')

    // Collapse the top-level ancestor while beach.jpg has focus
    rerender(
      <Tree
        ariaLabel="Media tree"
        treeData={SAMPLE_TREE}
        expandedKeys={[]}
        selectedKeys={['photos/2024/beach.jpg']}
      />
    )

    const photos = screen.getByRole('treeitem', { name: 'Photos' })
    expect(photos).toHaveAttribute('tabindex', '0')
    expect(photos).toHaveFocus()
    expect(screen.getAllByRole('treeitem').filter((el) => el.tabIndex === 0)).toHaveLength(1)
  })
})
