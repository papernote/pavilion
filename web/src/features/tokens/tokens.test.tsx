import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it } from 'vitest'
import { createAccount, FakeShareServer } from '@/features/sharing/testing/fakeShareServer'
import { renderAs } from '@/features/sharing/testing/renderAs'
import type { CreateTokenRequest } from '@/services/api/types'

const ada = await createAccount('ada', 'a')
let server: FakeShareServer

beforeEach(() => {
  server = new FakeShareServer(ada).install()
})

async function openForm() {
  renderAs(ada, '/settings/tokens')
  const create = await screen.findByRole('button', { name: 'Create token' }, { timeout: 10_000 })
  await waitFor(() => expect(create).toBeEnabled())
  await userEvent.click(create)
  return screen.findByRole('dialog', { name: 'Create an API token' })
}

describe('API tokens', () => {
  it('preselects no permission and requires one', async () => {
    const dialog = await openForm()
    const boxes = within(dialog).getAllByRole('checkbox')
    expect(boxes).toHaveLength(6)
    boxes.forEach((box) => expect(box).not.toBeChecked())
    await userEvent.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'laptop')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Create token' }))
    expect(await within(dialog).findByText('Choose at least one permission.')).toBeVisible()
    expect(server.sent('POST', '/tokens')).toHaveLength(0)
  })

  it('sends exactly the chosen permissions and shows the secret once', async () => {
    const dialog = await openForm()
    await userEvent.type(within(dialog).getByRole('textbox', { name: 'Name' }), 'laptop')
    await userEvent.click(within(dialog).getByRole('checkbox', { name: 'Read files' }))
    await userEvent.click(within(dialog).getByRole('checkbox', { name: 'Delete' }))
    await userEvent.click(within(dialog).getByRole('checkbox', { name: 'Delete' }))
    await userEvent.click(within(dialog).getByRole('button', { name: 'Create token' }))

    const result = await screen.findByRole('dialog', { name: 'Your API token' })
    const request = server.sent('POST', '/tokens')[0]?.body as CreateTokenRequest
    expect(request.scopes).toEqual(['files:read'])
    expect(request.expires_at).toBeGreaterThan(Date.now())
    expect(result).not.toHaveTextContent('secret_part')
    await userEvent.click(within(result).getByRole('button', { name: 'Show API token' }))
    expect(result).toHaveTextContent('secret_part')
    expect(result).toHaveTextContent(`pavilion login ${window.location.origin}`)
    await userEvent.click(within(result).getByRole('button', { name: 'Done' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(document.body).not.toHaveTextContent('secret_part')

    await userEvent.click(await screen.findByRole('button', { name: 'Revoke laptop' }))
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Revoke token' }))
    expect(await screen.findByText('You have no API tokens.')).toBeVisible()
  })

  it.each([
    ['a'.repeat(32), true],
    [null, false],
  ])('mentions the vault key only for a token with a device (%s)', async (device_id, mentioned) => {
    server.tokens = [
      {
        id: 'c'.repeat(32),
        name: 'cli',
        scopes: ['files:read'],
        created_at: 0,
        expires_at: null,
        last_used_at: null,
        device_id,
        user: { id: ada.id, username: 'ada' },
      },
    ]
    renderAs(ada, '/settings/tokens')
    await userEvent.click(await screen.findByRole('button', { name: 'Revoke cli' }, { timeout: 10_000 }))
    const dialog = await screen.findByRole('alertdialog')
    expect(/may still hold the vault key/.test(dialog.textContent)).toBe(mentioned)
    expect(within(dialog).queryAllByRole('link', { name: 'Security' })).toHaveLength(mentioned ? 1 : 0)
  })

  it('says when the external API is switched off, but still creates tokens', async () => {
    const dialog = await openForm()
    expect(screen.getByText(/The external API is switched off on this server/)).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: 'Create token' })).toBeEnabled()
  })

  it('shows no such notice while the external API is on', async () => {
    server.settings.external_api_enabled = true
    await openForm()
    expect(screen.queryByText(/switched off/)).not.toBeInTheDocument()
  })
})
