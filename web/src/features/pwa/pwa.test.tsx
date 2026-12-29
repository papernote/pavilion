import { act, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, onTestFinished, vi } from 'vitest'
import { renderApp, renderUi } from '@/test/utils'

const page = (entry: string) => `<html><head><script type="module" src="${entry}"></script></head></html>`

/** Each test gets fresh modules, because the state belongs to the page. */
async function load() {
  vi.resetModules()
  const updates = await import('@/services/pwa/updates')
  const install = await import('@/services/pwa/install')
  const { UpdateNotice } = await import('./UpdateNotice')
  const { AppCard } = await import('./AppCard')
  return { updates, install, UpdateNotice, AppCard }
}

function serve(entry: string) {
  const fetch = vi.fn(() => Promise.resolve(new Response(page(entry))))
  vi.stubGlobal('fetch', fetch)
  onTestFinished(() => {
    vi.unstubAllGlobals()
  })
  return fetch
}

beforeEach(() => {
  const script = document.createElement('script')
  script.type = 'module'
  script.setAttribute('src', '/assets/index-1.js')
  document.head.append(script)
  onTestFinished(() => script.remove())
})

describe('update notice', () => {
  it('stays hidden while the server has the same version', async () => {
    const { updates, UpdateNotice } = await load()
    serve('/assets/index-1.js')
    renderUi(<UpdateNotice />)
    await act(() => updates.checkForUpdate())
    expect(screen.queryByRole('button', { name: 'Reload' })).not.toBeInTheDocument()
  })

  it('reloads only on request and never while work is held', async () => {
    const { updates, UpdateNotice } = await load()
    serve('/assets/index-2.js')
    const onReload = vi.fn()
    renderUi(<UpdateNotice onReload={onReload} />)
    const release = updates.holdUpdates()
    await act(() => updates.checkForUpdate())
    expect(screen.getByRole('button', { name: 'Reload' })).toBeDisabled()
    const releaseSecond = updates.holdUpdates()
    act(() => {
      release()
      release()
    })
    expect(screen.getByRole('button', { name: 'Reload' })).toBeDisabled()
    act(releaseSecond)
    expect(onReload).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole('button', { name: 'Reload' }))
    expect(onReload).toHaveBeenCalledOnce()
  })

  it('can be postponed and stays reachable in the settings', async () => {
    const { updates, UpdateNotice, AppCard } = await load()
    serve('/assets/index-2.js')
    renderUi(
      <>
        <UpdateNotice />
        <AppCard />
      </>,
    )
    await act(() => updates.checkForUpdate())
    expect(screen.getAllByRole('button', { name: 'Reload' })).toHaveLength(2)
    await userEvent.click(screen.getByRole('button', { name: 'Later' }))
    await vi.waitFor(() => expect(screen.getAllByRole('button', { name: 'Reload' })).toHaveLength(1))
  })

  it.each(['vite:preloadError', 'online'])('checks the server at start and after %s', async (event) => {
    const { updates } = await load()
    const fetch = serve('/assets/index-1.js')
    fetch.mockRejectedValueOnce(new TypeError('offline'))
    updates.startUpdates()
    expect(fetch).toHaveBeenCalledOnce()
    fetch.mockImplementation(() => Promise.resolve(new Response(page('/assets/index-2.js'))))
    window.dispatchEvent(new Event(event))
    await vi.waitFor(() => expect(updates.getUpdateState().available).toBe(true))
  })
})

describe('installation', () => {
  it('shows nothing where the browser offers nothing', async () => {
    const { AppCard } = await load()
    renderUi(<AppCard />)
    expect(screen.queryByRole('heading', { name: 'App' })).not.toBeInTheDocument()
  })

  it('opens the prompt of the browser once', async () => {
    const { install, AppCard } = await load()
    install.captureInstallPrompt()
    renderUi(<AppCard />)
    const prompt = vi.fn(() => Promise.resolve())
    const event = Object.assign(new Event('beforeinstallprompt', { cancelable: true }), { prompt })
    act(() => void window.dispatchEvent(event))
    expect(event.defaultPrevented).toBe(true)
    await userEvent.click(screen.getByRole('button', { name: 'Install app' }))
    expect(prompt).toHaveBeenCalledOnce()
    expect(screen.queryByRole('button', { name: 'Install app' })).not.toBeInTheDocument()
  })

  it('explains the way on iOS without promising background uploads', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)')
    const { AppCard } = await load()
    renderUi(<AppCard />)
    expect(screen.getByText(/Add to Home Screen.*only while Pavilion is open/)).toBeVisible()
  })
})

it('names a lost connection honestly', async () => {
  const { refresh } = renderApp('/files', { status: 'error', message: 'x', offline: true })
  expect(await screen.findByText('No connection to your server')).toBeVisible()
  expect(screen.getByText(/not available offline/)).toBeVisible()
  await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
  expect(refresh).toHaveBeenCalledOnce()
})
