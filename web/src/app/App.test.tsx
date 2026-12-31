import { renderHook, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { useReportTransfers } from '@/features/transfers/activity'
import { renderApp, setViewport, testUser } from '@/test/utils'

const admin = { status: 'authenticated', user: testUser({ role: 'admin' }) } as const

describe('access', () => {
  it('sends visitors to sign-in and remembers where they were going', async () => {
    const { router } = renderApp('/recent', { status: 'unauthenticated' })
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeVisible()
    expect(router.state.location.state).toEqual({ from: '/recent' })
  })

  it('returns signed-in users to the page they asked for', async () => {
    renderApp({ pathname: '/login', state: { from: '/recent' } }, admin)
    expect(await screen.findByRole('heading', { level: 1, name: 'Recent' })).toBeVisible()
  })

  it('opens My Files by default', async () => {
    const { router } = renderApp('/')
    expect(await screen.findByRole('heading', { level: 1, name: 'My Files' })).toBeVisible()
    expect(router.state.location.pathname).toBe('/files')
    expect(document.title).toBe('My Files - Pavilion')
  })

  it('tells a user on every page that the account will be deleted', async () => {
    const deletion = { scheduled_by: 'root', scheduled_at: 0, due_at: Date.UTC(2030, 0, 15, 12) }
    renderApp('/files', { status: 'authenticated', user: testUser({ deletion }) })
    const notice = await screen.findByText(/This account and all its files will be deleted on/)
    expect(notice).toHaveTextContent(/Jan 15, 2030/)
    expect(notice).toHaveTextContent('The administrator root scheduled this.')
    await userEvent.click(screen.getByRole('link', { name: 'Starred' }))
    await screen.findByRole('heading', { level: 1, name: 'Starred' })
    expect(screen.getByText(/This account and all its files will be deleted on/)).toBeVisible()
  })

  it('serves public shares without a session', async () => {
    renderApp('/s/abc', { status: 'unauthenticated' })
    expect(await screen.findByRole('heading', { level: 1, name: 'Shared with you' })).toBeVisible()
    expect(screen.queryByRole('navigation')).not.toBeInTheDocument()
  })

  it('shows administration only to administrators', async () => {
    renderApp('/files', admin)
    expect(await screen.findByRole('link', { name: 'Administration' })).toBeVisible()
  })

  it('hides administration from users and rejects its address', async () => {
    const { router } = renderApp('/admin')
    await screen.findByRole('heading', { level: 1, name: 'My Files' })
    expect(router.state.location.pathname).toBe('/files')
    expect(screen.getByRole('link', { name: 'Settings' })).toBeVisible()
    expect(screen.queryByRole('link', { name: 'Administration' })).not.toBeInTheDocument()
  })

  it('shows a page for unknown addresses', async () => {
    renderApp('/nope')
    expect(await screen.findByText('Page not found')).toBeVisible()
  })
})

describe('desktop navigation', () => {
  it('navigates, marks the current page and moves focus to the content', async () => {
    renderApp('/files')
    const nav = await screen.findByRole('navigation', { name: 'Main' })
    await userEvent.click(within(nav).getByRole('link', { name: 'Starred' }))
    expect(await screen.findByRole('heading', { level: 1, name: 'Starred' })).toBeVisible()
    expect(within(nav).getByRole('link', { name: 'Starred' })).toHaveAttribute('aria-current', 'page')
    expect(screen.getByRole('main')).toHaveFocus()
    expect(screen.queryByRole('navigation', { name: 'Sections' })).not.toBeInTheDocument()
  })

  it('collapses the sidebar and remembers it', async () => {
    renderApp('/files')
    await userEvent.click(await screen.findByRole('button', { name: 'Collapse sidebar' }))
    expect(screen.getByRole('button', { name: 'Expand sidebar' })).toHaveAttribute('aria-expanded', 'false')
    expect(screen.getByRole('link', { name: 'Trash' })).toBeVisible()
    expect(screen.getByText('Trash')).not.toBeVisible()
    expect(localStorage.getItem('pavilion-sidebar-collapsed')).toBe('true')
  })

  it('keeps the storage usage in the collapsed sidebar', async () => {
    localStorage.setItem('pavilion-sidebar-collapsed', 'true')
    renderApp('/files', { status: 'authenticated', user: testUser({ used_bytes: 512, quota_bytes: 1024 }) })
    const usage = await screen.findByRole('progressbar', { name: /used$/ })
    expect(usage).toBeVisible()
    expect(usage).toHaveAttribute('aria-valuenow', '50')
  })

  it('signs out after a confirmation', async () => {
    const { signOut } = renderApp('/files')
    await userEvent.click(await screen.findByRole('button', { name: 'Sign out' }))
    const dialog = await screen.findByRole('alertdialog', { name: 'Sign out?' })
    expect(signOut).not.toHaveBeenCalled()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Sign out' }))
    expect(signOut).toHaveBeenCalledOnce()
  })

  it('warns before signing out during transfers', async () => {
    const { signOut } = renderApp('/files')
    const button = await screen.findByRole('button', { name: 'Sign out' })
    renderHook(() => useReportTransfers(2))
    await userEvent.click(button)
    const dialog = await screen.findByRole('alertdialog', { name: 'Sign out during transfers?' })
    expect(signOut).not.toHaveBeenCalled()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Sign out' }))
    expect(signOut).toHaveBeenCalledOnce()
  })
})

describe('mobile navigation', () => {
  it('uses the bottom bar', async () => {
    setViewport('mobile')
    renderApp('/files')
    const nav = await screen.findByRole('navigation', { name: 'Sections' })
    expect(screen.queryByRole('navigation', { name: 'Main' })).not.toBeInTheDocument()
    await userEvent.click(within(nav).getByRole('link', { name: 'Recent' }))
    expect(await screen.findByRole('heading', { level: 1, name: 'Recent' })).toBeVisible()
  })

  it('names the icons of the bottom bar without visible labels', async () => {
    setViewport('mobile')
    renderApp('/files')
    const nav = await screen.findByRole('navigation', { name: 'Sections' })
    const links = within(nav).getAllByRole('link')
    expect(links.map((link) => link.getAttribute('aria-label'))).toEqual(['My Files', 'Shared', 'Recent', 'Starred'])
    expect(nav).toHaveTextContent(/^$/)
  })

  it('keeps storage and the remaining pages in the account sheet', async () => {
    setViewport('mobile')
    renderApp('/files', admin)
    await userEvent.click(await screen.findByRole('button', { name: 'Account of ada' }))
    const sheet = await screen.findByRole('dialog', { name: 'ada' })
    expect(within(sheet).getByRole('group', { name: 'Storage' })).toBeVisible()
    expect(within(sheet).getAllByRole('menuitem').map((item) => item.textContent)).toEqual(['Trash', 'Settings', 'Administration', 'Sign out'])
    await userEvent.click(within(sheet).getByRole('menuitem', { name: 'Trash' }))
    expect(await screen.findByRole('heading', { level: 1, name: 'Trash' })).toBeVisible()
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })
})
