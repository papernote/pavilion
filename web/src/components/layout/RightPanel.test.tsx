import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { createMemoryRouter } from 'react-router'
import { RouterProvider } from 'react-router/dom'
import { describe, expect, it } from 'vitest'
import { SessionContext } from '@/app/session'
import { renderUi, sessionValue, setViewport } from '@/test/utils'
import { AppShell } from './AppShell'
import { RightPanel } from './RightPanel'
import { TopBarContent } from './TopBar'

function Page() {
  const [open, setOpen] = useState(true)
  return (
    <>
      <TopBarContent>Search slot</TopBarContent>
      <RightPanel open={open} onClose={() => setOpen(false)} title="Details">
        Panel content
      </RightPanel>
    </>
  )
}

function renderShell() {
  const element = (
    <AppShell>
      <Page />
    </AppShell>
  )
  const router = createMemoryRouter([{ path: '*', element }])
  renderUi(
    <SessionContext value={sessionValue()}>
      <RouterProvider router={router} />
    </SessionContext>,
  )
}

describe('shell slots', () => {
  it('places page content in the top bar and side panel on desktop', async () => {
    renderShell()
    expect(screen.getByRole('banner')).toHaveTextContent('Search slot')
    expect(screen.getByRole('complementary', { name: 'Details' })).toHaveTextContent('Panel content')
    await userEvent.click(screen.getByRole('button', { name: 'Close panel' }))
    expect(screen.queryByRole('complementary')).not.toBeInTheDocument()
  })

  it('shows the panel as a bottom sheet on mobile', async () => {
    setViewport('mobile')
    renderShell()
    expect(screen.getByRole('dialog', { name: 'Details' })).toHaveTextContent('Panel content')
    await userEvent.keyboard('{Escape}')
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })
})
