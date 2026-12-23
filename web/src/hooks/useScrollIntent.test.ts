/**
 * @vitest-environment jsdom
 */
import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useScrollIntent } from './useScrollIntent'

function setScrollY(y: number) {
  Object.defineProperty(window, 'scrollY', {
    value: y,
    writable: true,
    configurable: true,
  })
}

function scrollToY(y: number) {
  act(() => {
    setScrollY(y)
    window.dispatchEvent(new Event('scroll'))
  })
}

describe('useScrollIntent', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    setScrollY(0)
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it('keeps the same ScrollIntent reference across repeated same-direction scrolls', () => {
    const { result } = renderHook(() => useScrollIntent(1500))

    expect(result.current).toEqual({ direction: 'idle', atTop: true })

    // First downward scroll past TOP_THRESHOLD transitions state once.
    scrollToY(50)
    expect(result.current).toEqual({ direction: 'down', atTop: false })
    const afterFirstDown = result.current

    // Subsequent downward scrolls must keep the exact same object reference.
    for (let i = 2; i <= 20; i++) {
      scrollToY(i * 50)
      expect(result.current).toBe(afterFirstDown)
    }

    // Reversing direction updates state once, then stays referentially stable.
    scrollToY(950)
    expect(result.current).toEqual({ direction: 'up', atTop: false })
    const afterFirstUp = result.current
    expect(afterFirstUp).not.toBe(afterFirstDown)

    scrollToY(900)
    scrollToY(850)
    expect(result.current).toBe(afterFirstUp)
  })

  it('settles to idle after idleMs and avoids redundant idle updates', () => {
    const { result } = renderHook(() => useScrollIntent(500))

    scrollToY(100)
    expect(result.current).toEqual({ direction: 'down', atTop: false })

    act(() => {
      vi.advanceTimersByTime(500)
    })
    expect(result.current).toEqual({ direction: 'idle', atTop: false })
    const idleRef = result.current

    // Tiny jitter (< 2px) while already idle and not atTop keeps the same reference.
    scrollToY(101)
    expect(result.current).toBe(idleRef)
  })

  it('attaches no scroll listener when enabled is false', () => {
    const addSpy = vi.spyOn(window, 'addEventListener')
    const { result } = renderHook(() => useScrollIntent(1500, false))

    expect(addSpy.mock.calls.some(([type]) => type === 'scroll')).toBe(false)

    scrollToY(200)
    expect(result.current).toEqual({ direction: 'idle', atTop: true })
  })

  it('syncs lastY to current window.scrollY when re-enabled after viewport change', () => {
    const { result, rerender } = renderHook(
      ({ enabled }) => useScrollIntent(1500, enabled),
      { initialProps: { enabled: false } },
    )

    // Page scrolled to 500px while disabled (e.g. desktop viewport).
    setScrollY(500)

    // Re-enable (e.g. resized below mobile breakpoint).
    rerender({ enabled: true })

    // Scrolling up to 480px should be detected as "up", not "down" from 0.
    scrollToY(480)
    expect(result.current).toEqual({ direction: 'up', atTop: false })
  })
})
