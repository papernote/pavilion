import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import { LanguageSelect } from '@/components/common/LanguageSelect'
import { renderUi } from '@/test/utils'

const isHighlighted = () => screen.getByRole('combobox').parentElement?.classList.contains('Mui-focused')

async function open() {
  renderUi(<LanguageSelect />)
  await userEvent.click(screen.getByRole('combobox'))
  return screen.findByRole('listbox')
}

const closed = () => waitFor(() => expect(screen.queryByRole('listbox')).toBeNull())

it('does not stay highlighted after a click outside the menu', async () => {
  await open()
  await userEvent.click(document.querySelector('.MuiBackdrop-root') as Element)
  await closed()
  await waitFor(() => expect(isHighlighted()).toBe(false))
})

it('does not stay highlighted after choosing with the mouse', async () => {
  await open()
  await userEvent.click(screen.getByRole('option', { selected: true }))
  await closed()
  await waitFor(() => expect(isHighlighted()).toBe(false))
})

it('stays focused when closed with the keyboard', async () => {
  await open()
  await userEvent.keyboard('{Escape}')
  await closed()
  expect(screen.getByRole('combobox')).toHaveFocus()
  expect(isHighlighted()).toBe(true)
})
