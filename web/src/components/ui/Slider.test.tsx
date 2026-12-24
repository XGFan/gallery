import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Slider } from './Slider'

describe('Slider', () => {
  afterEach(() => {
    cleanup()
  })

  it('forwards id and associates with a label element', () => {
    const onChange = vi.fn()
    render(
      <div>
        <label htmlFor="columns-slider">Columns</label>
        <Slider id="columns-slider" min={1} max={10} value={4} onChange={onChange} />
      </div>
    )

    const slider = screen.getByRole('slider', { name: 'Columns' })
    expect(slider).toHaveAttribute('id', 'columns-slider')
    expect(slider).toHaveValue('4')

    fireEvent.change(slider, { target: { value: '6' } })
    expect(onChange).toHaveBeenCalledWith(6)
  })

  it('forwards aria-label and aria-labelledby and applies peer focus-visible ring classes', () => {
    const { container } = render(
      <div>
        <span id="slider-heading">Zoom Level</span>
        <Slider
          min={1}
          max={5}
          value={3}
          onChange={() => {}}
          aria-label="Fallback Label"
          aria-labelledby="slider-heading"
        />
      </div>
    )

    const input = screen.getByRole('slider', { name: 'Zoom Level' })
    expect(input).toHaveClass('peer')
    expect(input).toHaveAttribute('aria-label', 'Fallback Label')
    expect(input).toHaveAttribute('aria-labelledby', 'slider-heading')

    const thumb = container.querySelector('div[style*="left:"]')
    expect(thumb).toHaveClass(
      'peer-focus-visible:ring-2',
      'peer-focus-visible:ring-accent',
      'peer-focus-visible:ring-offset-2'
    )
  })
})
