import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it } from 'vitest'
import { FakeFileServer } from '@/features/files/testing/fakeFileServer'
import { describeTimeLeft } from '@/features/files/trash'
import { renderApp } from '@/test/utils'

let server: FakeFileServer

beforeEach(() => {
  server = new FakeFileServer().install()
})

const sent = () => server.requests.filter(({ method, path }) => method === 'POST' && path === '/trash/cleanup').map(({ body }) => body)

async function choose(name: string) {
  await userEvent.click(await screen.findByRole('combobox', { name: 'Delete items permanently' }, { timeout: 10_000 }))
  await userEvent.click(await screen.findByRole('option', { name }))
}

describe('trash setting', () => {
  it('saves a longer time, or a shorter one that deletes nothing, without asking', async () => {
    const { refresh } = renderApp('/settings')
    await choose('After 90 days')
    await waitFor(() => expect(sent()).toEqual([{ days: 90, items: 0 }]))
    await waitFor(() => expect(refresh).toHaveBeenCalled())
    await choose('After 7 days')
    await waitFor(() => expect(sent()).toHaveLength(2))
    expect(screen.queryByRole('alertdialog')).toBeNull()
  })

  it('asks before a shorter time deletes items, and asks again when they became more', async () => {
    server.expiredItems = 3
    renderApp('/settings')
    await choose('After 1 day')
    const dialog = await screen.findByRole('alertdialog', { name: 'Delete 3 items permanently?' })
    expect(sent()).toHaveLength(0)
    server.expiredItems = 4
    await userEvent.click(within(dialog).getByRole('button', { name: 'Delete' }))
    expect(await within(dialog).findByText(/would delete more items/)).toBeVisible()
    expect(dialog).toHaveAccessibleName('Delete 4 items permanently?')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Delete' }))
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull())
    expect(sent()).toEqual([{ days: 1, items: 3 }, { days: 1, items: 4 }])
  })

  it('keeps the trash forever without asking', async () => {
    server.expiredItems = 3
    renderApp('/settings')
    await choose('Never')
    await waitFor(() => expect(sent()).toEqual([{ days: 0, items: 0 }]))
    expect(screen.queryByRole('alertdialog')).toBeNull()
  })

  it('changes nothing when the user cancels', async () => {
    server.expiredItems = 3
    renderApp('/settings')
    await choose('After 7 days')
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull())
    expect(sent()).toHaveLength(0)
    expect(screen.getByRole('combobox', { name: 'Delete items permanently' })).toHaveTextContent('After 30 days')
  })
})

describe('time left', () => {
  const day = 86_400_000

  it.each([
    [0, 30, '30 days left'],
    [29 * day + 1, 30, '1 day left'],
    [30 * day, 30, 'Deleted within the hour'],
  ])('after %i ms of %i days', (age, days, text) => {
    expect(describeTimeLeft(1000, days, 1000 + age)).toBe(text)
  })
})
