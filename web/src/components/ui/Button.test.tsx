import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { Button } from './Button'

describe('Button', () => {
  afterEach(() => {
    cleanup()
  })

  it('defaults to type="button" and applies surface focus-visible ring', () => {
    render(<Button>Save</Button>)
    const btn = screen.getByRole('button', { name: 'Save' })
    expect(btn).toHaveAttribute('type', 'button')
    expect(btn).toHaveClass('focus-visible:ring-focus-ring')
    expect(btn).toHaveClass('focus-visible:ring-offset-2')
  })

  it('uses white focus-visible ring for glass-icon variant', () => {
    render(
      <Button variant="glass-icon" size="icon" aria-label="Next item">
        <span>N</span>
      </Button>
    )
    const btn = screen.getByRole('button', { name: 'Next item' })
    expect(btn).toHaveAttribute('type', 'button')
    expect(btn).toHaveClass('focus-visible:ring-white')
  })

  it('enforces aria-label in TypeScript when size="icon" is used', () => {
    // @ts-expect-error size="icon" requires an aria-label prop
    const missingLabel = <Button size="icon">X</Button>
    expect(missingLabel).toBeDefined()
  })
})
