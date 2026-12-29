import Box from '@mui/material/Box'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it } from 'vitest'
import { AnimationSwitch } from '@/components/common/AnimationSwitch'
import { renderUi } from '@/test/utils'
import { motion } from './motion'
import { ANIMATIONS_STORAGE_KEY } from './useAnimations'

const isOff = () => document.documentElement.hasAttribute('data-no-animations')
const styles = () =>
  document.adoptedStyleSheets.flatMap((sheet) => [...sheet.cssRules].map((rule) => rule.cssText)).join('\n')

afterEach(() => document.documentElement.removeAttribute('data-no-animations'))

describe('motion', () => {
  it('works as a style of any component', () => {
    renderUi(<Box component="ul" sx={{ p: 1, ...motion.fade }} />)
    const css = styles()
    const [, name] = /animation:.*(animation-\w+)/.exec(css) ?? []
    expect(name).toBeDefined()
    expect(css).toContain(`@keyframes ${name}`)
  })
})

describe('animation setting', () => {
  it('is on by default, and turns all motion off and on again', async () => {
    renderUi(<AnimationSwitch />)
    const control = screen.getByRole('switch', { name: 'Animations' })
    expect(control).toBeChecked()
    expect(isOff()).toBe(false)

    await userEvent.click(control)
    expect(isOff()).toBe(true)
    expect(localStorage.getItem(ANIMATIONS_STORAGE_KEY)).toBe('false')

    await userEvent.click(control)
    expect(isOff()).toBe(false)
  })

  it('restores the stored choice', () => {
    localStorage.setItem(ANIMATIONS_STORAGE_KEY, 'false')
    renderUi(<AnimationSwitch />)
    expect(screen.getByRole('switch', { name: 'Animations' })).not.toBeChecked()
    expect(isOff()).toBe(true)
  })
})
