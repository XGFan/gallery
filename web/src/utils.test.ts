/**
 * @vitest-environment jsdom
 */
import { describe, expect, it, vi, beforeEach } from 'vitest'
import { resp2Image, getMixedMode, setMixedMode, buildSwipeSequence } from './utils'
import type { ImgData } from './types'

describe('resp2Image', () => {
  it('maps a media page in server order', () => {
    const result = resp2Image({
      items: [
        { type: 'video', name: 'a.mp4', path: 'dir/a.mp4', width: 640, height: 360, duration_sec: 12 },
        { type: 'image', name: 'b.jpg', path: 'dir/b.jpg', width: 800, height: 600 }
      ],
      total: 2, offset: 0, limit: 300
    }, 'media')

    expect(result).toMatchObject([
      { imageType: 'video', videoSrc: '/video/dir/a.mp4', src: '/poster/dir/a.mp4', durationSec: 12 },
      { imageType: 'image', src: '/thumbnail/dir/b.jpg', originalSrc: '/file/dir/b.jpg' }
    ])
  })

  it('maps static image formats to /thumbnail/ src and /file/ originalSrc across modes', () => {
    const paged = resp2Image({
      items: [
        { type: 'image', name: 'a.jpg', path: 'album/a.jpg', width: 4000, height: 3000 },
        { type: 'image', name: 'b.jpeg', path: 'album/b.jpeg', width: 2560, height: 3838 },
        { type: 'image', name: 'c.png', path: 'album/my photo.png', width: 1200, height: 800 },
        { type: 'image', name: 'd.bmp', path: 'album/d.BMP', width: 800, height: 600 },
        { type: 'image', name: 'gif_photo.jpg', path: 'album/gif_photo.jpg', width: 1000, height: 1000 },
      ],
      total: 5, offset: 0, limit: 300
    }, 'media')

    expect(paged).toMatchObject([
      { src: '/thumbnail/album/a.jpg', originalSrc: '/file/album/a.jpg' },
      { src: '/thumbnail/album/b.jpeg', originalSrc: '/file/album/b.jpeg' },
      { src: '/thumbnail/album/my%20photo.png', originalSrc: '/file/album/my%20photo.png' },
      { src: '/thumbnail/album/d.BMP', originalSrc: '/file/album/d.BMP' },
      { src: '/thumbnail/album/gif_photo.jpg', originalSrc: '/file/album/gif_photo.jpg' },
    ])

    const imageMode = resp2Image([
      { name: 'e.jpg', path: 'album/e.jpg', width: 2000, height: 1500 }
    ], 'image')
    expect(imageMode).toMatchObject([
      { src: '/thumbnail/album/e.jpg', originalSrc: '/file/album/e.jpg' }
    ])

    const unpaged = resp2Image({
      images: [{ name: 'f.png', path: 'album/f.png', width: 1920, height: 1080 }],
      videos: []
    }, 'media')
    expect(unpaged).toMatchObject([
      { src: '/thumbnail/album/f.png', originalSrc: '/file/album/f.png' }
    ])

    const random = resp2Image(
      { name: 'r.jpg', path: 'album/r.jpg', parent: 'album', width: 4000, height: 3000 },
      'random'
    )
    expect(random).toMatchObject([
      { key: 'album/r.jpg', src: '/thumbnail/album/r.jpg', originalSrc: '/file/album/r.jpg', imageType: 'image' }
    ])
  })

  it('bypasses /thumbnail/ for GIF images case-insensitively and omits originalSrc', () => {
    const paged = resp2Image({
      items: [
        { type: 'image', name: 'a.gif', path: 'anim/a.gif', width: 800, height: 600 },
        { type: 'image', name: 'b.GIF', path: 'anim/b.GIF', width: 2400, height: 1800 },
        { type: 'image', name: 'c.Gif', path: 'anim/my clip.Gif', width: 640, height: 480 },
      ],
      total: 3, offset: 0, limit: 300
    }, 'media')

    expect(paged.map(item => item.src)).toEqual([
      '/file/anim/a.gif',
      '/file/anim/b.GIF',
      '/file/anim/my%20clip.Gif',
    ])
    for (const item of paged) {
      expect(item.originalSrc).toBeUndefined()
      expect('originalSrc' in item).toBe(false)
    }

    const randomGif = resp2Image(
      { name: 'loop.GIF', path: 'anim/loop.GIF', parent: 'anim', width: 2000, height: 2000 },
      'random'
    )
    expect(randomGif).toHaveLength(1)
    expect(randomGif[0].src).toBe('/file/anim/loop.GIF')
    expect(randomGif[0].originalSrc).toBeUndefined()
  })

  it('maps media videos to poster/video sources with playable flag', () => {
    const canPlaySpy = vi.spyOn(HTMLMediaElement.prototype, 'canPlayType').mockReturnValue('probably')
    const response = {
      images: [],
      videos: [
        {
          name: 'clip',
          path: 'videos/clip.mp4',
          width: 640,
          height: 360,
          duration_sec: 65.4
        }
      ]
    }

    const result = resp2Image(response, 'media')
    const videoItem = result.find(item => item.imageType === 'video')

    expect(videoItem).toBeDefined()
    expect(videoItem?.src).toBe('/poster/videos/clip.mp4')
    expect(videoItem?.videoSrc).toBe('/video/videos/clip.mp4')
    expect(videoItem?.playable).toBe(true)
    expect(videoItem?.durationSec).toBe(65.4)

    canPlaySpy.mockRestore()
  })
})

describe('Mixed Mode storage', () => {
  beforeEach(() => {
    let store: Record<string, string> = {}
    vi.stubGlobal('localStorage', {
      getItem: vi.fn((key: string) => store[key] || null),
      setItem: vi.fn((key: string, value: string) => { store[key] = value }),
      clear: vi.fn(() => { store = {} }),
      removeItem: vi.fn((key: string) => { delete store[key] })
    })
  })

  it('defaults to true', () => {
    localStorage.clear()
    expect(getMixedMode()).toBe(true)
  })

  it('saves and retrieves mixed mode', () => {
    setMixedMode(false)
    expect(getMixedMode()).toBe(false)
    setMixedMode(true)
    expect(getMixedMode()).toBe(true)
  })
})

describe('buildSwipeSequence', () => {
  const mockData: ImgData[] = [
    { key: 'img1', src: '', imageType: 'image', name: 'img1', width: 100, height: 100 },
    { key: 'vid1', src: '', imageType: 'video', name: 'vid1', width: 100, height: 100 },
    { key: 'img2', src: '', imageType: 'image', name: 'img2', width: 100, height: 100 },
    { key: 'vid2', src: '', imageType: 'video', name: 'vid2', width: 100, height: 100 },
    { key: 'dir1', src: '', imageType: 'directory', name: 'dir1', width: 100, height: 100 },
  ]

  it('keeps all items when mixedMode is true', () => {
    const { sequence, initialIndex } = buildSwipeSequence(mockData, 'img2', true)
    expect(sequence).toEqual(mockData)
    expect(initialIndex).toBe(2)
  })

  it('filters by image type when mixedMode is false and entry is image', () => {
    const { sequence, initialIndex } = buildSwipeSequence(mockData, 'img2', false)
    expect(sequence).toHaveLength(2)
    expect(sequence[0].key).toBe('img1')
    expect(sequence[1].key).toBe('img2')
    expect(initialIndex).toBe(1)
  })

  it('filters by video type when mixedMode is false and entry is video', () => {
    const { sequence, initialIndex } = buildSwipeSequence(mockData, 'vid2', false)
    expect(sequence).toHaveLength(2)
    expect(sequence[0].key).toBe('vid1')
    expect(sequence[1].key).toBe('vid2')
    expect(initialIndex).toBe(1)
  })

  it('handles entry not found by returning all data and index 0', () => {
    const { sequence, initialIndex } = buildSwipeSequence(mockData, 'not-exists', true)
    expect(sequence).toEqual(mockData)
    expect(initialIndex).toBe(0)
  })

  it('handles entry not found with mixedMode false by returning all data and index 0', () => {
    const { sequence, initialIndex } = buildSwipeSequence(mockData, 'not-exists', false)
    expect(sequence).toEqual(mockData)
    expect(initialIndex).toBe(0)
  })

  it('handles directory type by returning all data if mixedMode is true', () => {
    const { sequence, initialIndex } = buildSwipeSequence(mockData, 'dir1', true)
    expect(sequence).toEqual(mockData)
    expect(initialIndex).toBe(4)
  })

  it('handles directory type by returning only directories if mixedMode is false', () => {
    const { sequence, initialIndex } = buildSwipeSequence(mockData, 'dir1', false)
    expect(sequence).toHaveLength(1)
    expect(sequence[0].key).toBe('dir1')
    expect(initialIndex).toBe(0)
  })
})
