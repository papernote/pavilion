import { afterEach, describe, expect, it, onTestFinished, vi } from 'vitest'
import { api, ApiError, isOutcomeUnknown, onAccessLost, setCsrfToken } from './client'

const reply = (response: Response | Error) => {
  const fetch = vi.fn<(url: string, init: RequestInit) => Promise<Response>>(() =>
    response instanceof Error ? Promise.reject(response) : Promise.resolve(response),
  )
  vi.stubGlobal('fetch', fetch)
  return () => {
    const [url, init] = fetch.mock.lastCall ?? []
    return { url, method: init?.method, body: init?.body, headers: new Headers(init?.headers) }
  }
}

const failure = (status: number, code: string, headers = {}) =>
  Response.json({ error: { code, message: 'Details' } }, { status, headers })

const caught = (promise: Promise<unknown>) => promise.then(() => null, (error: unknown) => error as ApiError)

afterEach(() => {
  setCsrfToken(null)
  vi.unstubAllGlobals()
})

describe('api', () => {
  it('sends JSON with the CSRF token on writes only', async () => {
    setCsrfToken('token')
    const post = reply(Response.json({ id: 1 }))
    expect(await api.post<unknown>('/nodes', { a: null })).toEqual({ id: 1 })
    expect(post()).toMatchObject({ url: '/api/v1/nodes', method: 'POST', body: '{"a":null}' })
    expect(post().headers.get('X-CSRF-Token')).toBe('token')
    expect(post().headers.get('Content-Type')).toBe('application/json')

    const get = reply(Response.json({ nodes: [] }))
    await api.get('/nodes', { query: { view: 'all', parent: undefined, x: 'a b&c' } })
    expect(get().url).toBe('/api/v1/nodes?view=all&x=a+b%26c')
    expect(get().headers.has('X-CSRF-Token')).toBe(false)
  })

  it('transfers bytes and accepts empty answers', async () => {
    const put = reply(new Response(null, { status: 204 }))
    const bytes = Uint8Array.of(1, 2, 255)
    await api.putBytes('/uploads/a/chunks/0', bytes, { headers: { 'X-Chunk-SHA256': 'ab' } })
    expect(put().body).toBe(bytes)
    expect(put().headers.get('X-Chunk-SHA256')).toBe('ab')
    expect(put().headers.get('Content-Type')).toBe('application/octet-stream')
    reply(new Response(bytes))
    expect(Array.from(await api.getBytes('/x'))).toEqual([1, 2, 255])
  })

  it('exposes contract errors', async () => {
    reply(failure(429, 'rate_limited', { 'Retry-After': '30' }))
    const error = await caught(api.get('/x'))
    expect(error).toBeInstanceOf(ApiError)
    expect(error).toMatchObject({ status: 429, code: 'rate_limited', message: 'Details', retryAfter: 30 })
    expect(isOutcomeUnknown(error)).toBe(false)
  })

  it('separates lost answers from rejections', async () => {
    reply(new TypeError('Failed to fetch'))
    const network = await caught(api.post('/x'))
    expect(network).toMatchObject({ status: 0, code: 'network' })
    expect(isOutcomeUnknown(network)).toBe(true)
    reply(new Response('<html>Bad gateway</html>', { status: 502 }))
    const proxy = await caught(api.post('/x'))
    expect(proxy).toMatchObject({ status: 502, code: 'invalid_response' })
    expect(isOutcomeUnknown(proxy)).toBe(true)
    reply(new Response('<html>', { status: 200 }))
    expect(isOutcomeUnknown(await caught(api.post('/x')))).toBe(true)
  })

  it('rejects aborted requests with the reason of the signal', async () => {
    const controller = new AbortController()
    vi.stubGlobal('fetch', () => {
      controller.abort()
      return Promise.reject(new DOMException('Aborted', 'AbortError'))
    })
    await expect(api.get('/x', { signal: controller.signal })).rejects.toBe(controller.signal.reason)
  })

  it('gives up on JSON requests, but not on file contents', async () => {
    vi.useFakeTimers()
    onTestFinished(() => {
      vi.useRealTimers()
    })
    const signals: (AbortSignal | null | undefined)[] = []
    vi.stubGlobal('fetch', (_url: string, { signal }: RequestInit) => {
      signals.push(signal)
      return new Promise((_, reject) => signal?.addEventListener('abort', () => reject(new TypeError('Aborted'))))
    })
    const slow = caught(api.post('/x'))
    void api.putBytes('/chunk', new Uint8Array(1))
    await vi.advanceTimersByTimeAsync(10 * 60_000)
    const error = await slow
    expect(error).toMatchObject({ code: 'network' })
    expect(isOutcomeUnknown(error)).toBe(true)
    expect(signals[1]).toBeNull()
  })

  it('reports lost access, but not rejected credentials', async () => {
    const listener = vi.fn()
    const stop = onAccessLost(listener)
    reply(failure(401, 'unauthorized'))
    await caught(api.get('/x'))
    await caught(api.post('/auth/login', {}, { credentialCheck: true }))
    expect(listener.mock.calls).toEqual([['unauthorized']])
    reply(failure(403, 'device_required'))
    await caught(api.get('/x'))
    expect(listener).toHaveBeenLastCalledWith('device_required')
    reply(failure(403, 'forbidden'))
    await caught(api.get('/x'))
    expect(listener).toHaveBeenCalledTimes(2)
    stop()
  })
})
