import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { expect, it } from 'vitest'
import { SessionContext } from '@/app/session'
import { renderUi, sessionValue, testUser } from '@/test/utils'
import { Sidebar } from './Sidebar'

const open = (collapsed: boolean) => {
  const session = sessionValue({ status: 'authenticated', user: testUser({ role: 'admin' }) })
  renderUi(
    <SessionContext value={session}>
      <MemoryRouter>
        <Sidebar collapsed={collapsed} onToggle={() => undefined} />
      </MemoryRouter>
    </SessionContext>,
  )
  return session
}

it.each([
  { collapsed: false, page: 'link', button: 'button' },
  { collapsed: true, page: 'menuitem', button: 'menuitem' },
])('reaches every page and signs out, collapsed: $collapsed', async ({ collapsed, page, button }) => {
  const { signOut } = open(collapsed)
  expect(screen.getByRole('button', { name: collapsed ? 'Expand sidebar' : 'Collapse sidebar' })).toBeVisible()
  expect(screen.getByRole('group', { name: 'Storage' })).toBeVisible()
  if (collapsed) await userEvent.click(screen.getByRole('button', { name: 'Account of ada' }))
  for (const name of ['Settings', 'Administration']) expect(screen.getByRole(page, { name })).toBeVisible()
  await userEvent.click(screen.getByRole(button, { name: 'Sign out' }))
  await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Sign out' }))
  expect(signOut).toHaveBeenCalledOnce()
})
