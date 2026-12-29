import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { ThemeSelect } from '@/components/common/ThemeSelect'
import { renderUi, setViewport } from '@/test/utils'

const scheme = () => document.documentElement.getAttribute('data-color-scheme')

describe('theme', () => {
  it('follows the system by default', () => {
    setViewport('desktop', true)
    renderUi(<ThemeSelect />)
    expect(scheme()).toBe('dark')
    expect(screen.getByRole('button', { name: 'System' })).toHaveAttribute('aria-pressed', 'true')
  })

  it('switches and stores the choice', async () => {
    renderUi(<ThemeSelect />)
    expect(scheme()).toBe('light')
    await userEvent.click(screen.getByRole('button', { name: 'Dark' }))
    expect(scheme()).toBe('dark')
    expect(localStorage.getItem('pavilion-theme')).toBe('dark')
  })

  it('restores the stored choice over the system setting', () => {
    setViewport('desktop', true)
    localStorage.setItem('pavilion-theme', 'light')
    renderUi(<ThemeSelect />)
    expect(scheme()).toBe('light')
  })
})
