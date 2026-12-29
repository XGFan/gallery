/**
 * @vitest-environment jsdom
 */
import { cleanup, render, screen, fireEvent } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { GalleryItem } from './GalleryItem'
import type { ImgData } from '../types'

describe('GalleryItem', () => {
  const defaultSize = { width: 200, height: 200 }

  afterEach(() => {
    cleanup()
  })

  it('renders image with correct aria-label', () => {
    const item: ImgData = {
      key: 'img1',
      src: '/file/img1.jpg',
      imageType: 'image',
      name: 'img1',
      width: 100,
      height: 100
    }
    const onClick = vi.fn()

    render(<GalleryItem item={item} size={defaultSize} onClick={onClick} />)

    const buttons = screen.getAllByRole('button', { name: 'View image img1' })
    expect(buttons[0]).toBeInTheDocument()
    expect(buttons[0]).toHaveAttribute('tabIndex', '0')
    expect(buttons[0]).not.toHaveAttribute('aria-disabled')
    expect(buttons[0]).not.toHaveClass('opacity-60')
  })

  it('renders playable video with Play icon and correct aria-label', () => {
    const item: ImgData = {
      key: 'vid1',
      src: '/poster/vid1.mp4',
      videoSrc: '/video/vid1.mp4',
      imageType: 'video',
      name: 'vid1',
      width: 100,
      height: 100,
      playable: true
    }
    const onClick = vi.fn()

    render(<GalleryItem item={item} size={defaultSize} onClick={onClick} />)

    const buttons = screen.getAllByRole('button', { name: 'Play video vid1' })
    expect(buttons[0]).toBeInTheDocument()
    expect(buttons[0]).toHaveAttribute('data-testid', 'gallery-video-item')
    expect(buttons[0]).not.toHaveAttribute('aria-disabled')
    expect(buttons[0]).not.toHaveClass('opacity-60')
  })

  it('renders non-playable video with View aria-label (fully actionable)', () => {
    const item: ImgData = {
      key: 'vid-bad',
      src: '/poster/vid-bad.mkv',
      videoSrc: '/video/vid-bad.mkv',
      imageType: 'video',
      name: 'vid-bad',
      width: 100,
      height: 100,
      playable: false
    }
    const onClick = vi.fn()

    render(<GalleryItem item={item} size={defaultSize} onClick={onClick} />)

    const buttons = screen.getAllByRole('button', { name: 'View vid-bad' })
    expect(buttons[0]).toBeInTheDocument()
    expect(buttons[0]).toHaveAttribute('data-testid', 'gallery-video-item')
    expect(buttons[0]).not.toHaveAttribute('aria-disabled')
    expect(buttons[0]).toHaveClass('opacity-60')
    expect(buttons[0]).toHaveClass('cursor-pointer')
    expect(buttons[0]).toHaveAttribute('tabIndex', '0')
  })

  it('renders directory with correct aria-label', () => {
    const item: ImgData = {
      key: 'folder1',
      src: '/thumbnail/folder1',
      imageType: 'directory',
      name: 'folder1',
      width: 100,
      height: 100
    }
    const onClick = vi.fn()

    render(<GalleryItem item={item} size={defaultSize} onClick={onClick} />)

    const buttons = screen.getAllByRole('button', { name: 'Open folder folder1' })
    expect(buttons[0]).toBeInTheDocument()
  })

  it('calls onClick when clicked', () => {
    const item: ImgData = {
      key: 'img1',
      src: '/file/img1.jpg',
      imageType: 'image',
      name: 'img1',
      width: 100,
      height: 100
    }
    const onClick = vi.fn()

    render(<GalleryItem item={item} size={defaultSize} onClick={onClick} />)

    const buttons = screen.getAllByRole('button', { name: 'View image img1' })
    fireEvent.click(buttons[0])
    expect(onClick).toHaveBeenCalledTimes(1)
  })

  it('calls onClick for non-playable video', () => {
    const item: ImgData = {
      key: 'vid-bad',
      src: '/poster/vid-bad.mkv',
      videoSrc: '/video/vid-bad.mkv',
      imageType: 'video',
      name: 'vid-bad',
      width: 100,
      height: 100,
      playable: false
    }
    const onClick = vi.fn()

    render(<GalleryItem item={item} size={defaultSize} onClick={onClick} />)

    const buttons = screen.getAllByRole('button', { name: 'View vid-bad' })
    fireEvent.click(buttons[0])
    expect(onClick).toHaveBeenCalledTimes(1)
  })

  it('responds to keyboard Enter key', () => {
    const item: ImgData = {
      key: 'img1',
      src: '/file/img1.jpg',
      imageType: 'image',
      name: 'img1',
      width: 100,
      height: 100
    }
    const onClick = vi.fn()

    render(<GalleryItem item={item} size={defaultSize} onClick={onClick} />)

    const buttons = screen.getAllByRole('button', { name: 'View image img1' })
    fireEvent.keyDown(buttons[0], { key: 'Enter' })
    expect(onClick).toHaveBeenCalledTimes(1)
  })

  it('responds to keyboard Space key', () => {
    const item: ImgData = {
      key: 'img1',
      src: '/file/img1.jpg',
      imageType: 'image',
      name: 'img1',
      width: 100,
      height: 100
    }
    const onClick = vi.fn()

    render(<GalleryItem item={item} size={defaultSize} onClick={onClick} />)

    const buttons = screen.getAllByRole('button', { name: 'View image img1' })
    fireEvent.keyDown(buttons[0], { key: ' ' })
    expect(onClick).toHaveBeenCalledTimes(1)
  })

  it('includes duration in video aria-label and hides overlay badge from accessibility tree', () => {
    const item: ImgData = {
      key: 'vid-dur',
      src: '/poster/vid-dur.mp4',
      videoSrc: '/video/vid-dur.mp4',
      imageType: 'video',
      name: 'clip',
      width: 100,
      height: 100,
      playable: true,
      durationSec: 125
    }

    render(<GalleryItem item={item} size={defaultSize} onClick={vi.fn()} />)

    expect(screen.getByRole('button', { name: 'Play video clip, 2:05' })).toBeInTheDocument()
    const durationText = screen.getByText('2:05')
    expect(durationText.closest('[aria-hidden="true"]')).not.toBeNull()
  })

  it('hides fallback Video badge from accessibility tree when duration is absent', () => {
    const item: ImgData = {
      key: 'vid-nodur',
      src: '/poster/vid-nodur.mp4',
      videoSrc: '/video/vid-nodur.mp4',
      imageType: 'video',
      name: 'clip',
      width: 100,
      height: 100,
      playable: true
    }

    render(<GalleryItem item={item} size={defaultSize} onClick={vi.fn()} />)

    expect(screen.getByRole('button', { name: 'Play video clip' })).toBeInTheDocument()
    const videoBadge = screen.getByText('Video')
    expect(videoBadge.closest('[aria-hidden="true"]')).not.toBeNull()
  })

  it('renders /thumbnail/ src for static photos and /file/ src for GIFs', () => {
    const staticPhoto: ImgData = {
      key: 'album/photo.jpg',
      src: '/thumbnail/album/photo.jpg',
      originalSrc: '/file/album/photo.jpg',
      imageType: 'image',
      name: 'photo.jpg',
      width: 4000,
      height: 3000
    }
    const gifItem: ImgData = {
      key: 'album/anim.gif',
      src: '/file/album/anim.gif',
      imageType: 'image',
      name: 'anim.gif',
      width: 800,
      height: 600
    }

    const { rerender } = render(<GalleryItem item={staticPhoto} size={defaultSize} onClick={vi.fn()} />)
    expect(screen.getByRole('button', { name: 'View image photo.jpg' })).toBeInTheDocument()
    expect(screen.getByAltText('photo.jpg')).toHaveAttribute('src', '/thumbnail/album/photo.jpg')

    rerender(<GalleryItem item={gifItem} size={defaultSize} onClick={vi.fn()} />)
    expect(screen.getByRole('button', { name: 'View image anim.gif' })).toBeInTheDocument()
    expect(screen.getByAltText('anim.gif')).toHaveAttribute('src', '/file/album/anim.gif')
  })
})
