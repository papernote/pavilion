import { createHash } from 'node:crypto'
import { runInNewContext } from 'node:vm'
import { beforeEach, describe, expect, it } from 'vitest'
import { compileServiceWorker } from './serviceWorker.ts'

const ORIGIN = 'https://pavilion.example'
const ENTRY = '/assets/index-1.js'
const content: Record<string, string> = {
  '/index.html': 'shell',
  '/boot.css': 'css',
  [ENTRY]: 'entry',
  '/assets/map-1.bcmap': 'map',
}
const integrity = (path: string) => `sha256-${createHash('sha256').update(content[path] ?? '').digest('base64')}`
const list = (...paths: string[]) => Object.fromEntries(paths.map((path) => [path, integrity(path)]))
const script = await compileServiceWorker({
  version: 'v2',
  precache: list('/index.html', '/boot.css', ENTRY),
  onDemand: list('/assets/map-1.bcmap'),
})

interface FakeRequest {
  url: string
  method: string
  mode: string
  integrity?: string
}

type Handler = (event: unknown) => void

/** The parts of a browser that the worker uses. */
class Host {
  readonly stores = new Map<string, Map<string, Response>>()
  readonly handlers = new Map<string, Handler>()
  readonly fetched: string[] = []
  online = true
  full = false
  cacheControl = 'no-cache'
  files: Record<string, string> = { ...content }

  constructor() {
    const open = (name: string) => {
      const store = this.stores.get(name) ?? new Map<string, Response>()
      this.stores.set(name, store)
      return Promise.resolve({
        match: (path: string) => Promise.resolve(store.get(path)?.clone()),
        put: (path: string, response: Response) =>
          this.full ? Promise.reject(new Error('QuotaExceededError')) : Promise.resolve(void store.set(path, response)),
      })
    }
    const self = {
      location: { origin: ORIGIN },
      clients: { claim: () => Promise.resolve() },
      addEventListener: (type: string, handler: Handler) => this.handlers.set(type, handler),
    }
    const caches = {
      open,
      keys: () => Promise.resolve([...this.stores.keys()]),
      delete: (name: string) => Promise.resolve(this.stores.delete(name)),
    }
    // Called with new, so it must not be an arrow function.
    const Request = function (path: string, init: { integrity: string }) {
      return { url: ORIGIN + path, integrity: init.integrity }
    }
    runInNewContext(script, { self, caches, Request, URL, fetch: (request: FakeRequest) => this.fetch(request) })
  }

  private fetch(request: FakeRequest): Promise<Response> {
    const { pathname } = new URL(request.url)
    this.fetched.push(pathname)
    if (!this.online) return Promise.reject(new TypeError('Failed to fetch'))
    const body = this.files[pathname]
    const hash = createHash('sha256').update(body ?? '').digest('base64')
    if (request.integrity !== undefined && request.integrity !== `sha256-${hash}`) {
      return Promise.reject(new TypeError('Integrity'))
    }
    const response = new Response(body ?? 'live', { headers: { 'Cache-Control': this.cacheControl } })
    return Promise.resolve(Object.defineProperty(response, 'type', { value: 'basic' }))
  }

  async run(type: string, data: object = {}): Promise<void> {
    let work: Promise<unknown> = Promise.resolve()
    this.handlers.get(type)?.({ ...data, waitUntil: (promise: Promise<unknown>) => (work = promise) })
    await work
  }

  /** Null when the worker leaves the request to the browser. */
  async request(url: string, init: Partial<FakeRequest> = {}): Promise<string | null> {
    const answers: Promise<Response>[] = []
    const request = { url: new URL(url, ORIGIN).href, method: 'GET', mode: 'cors', ...init }
    this.handlers.get('fetch')?.({ request, respondWith: (response: Promise<Response>) => answers.push(response) })
    const answer = await answers[0]
    return answer ? answer.text() : null
  }

  paths = () => [...(this.stores.get('pavilion-static-v2')?.keys() ?? [])].sort()
}

const navigate = { mode: 'navigate' }
let host: Host

beforeEach(async () => {
  host = new Host()
  await host.run('install')
})

describe('service worker', () => {
  it('stores only the listed files', () => {
    expect(host.paths()).toEqual([ENTRY, '/boot.css', '/index.html'].sort())
  })

  it('does not install with files of another version or with no-store answers', async () => {
    const other = new Host()
    other.files['/index.html'] = 'newer shell'
    await expect(other.run('install')).rejects.toThrow('Integrity')
    const forbidden = new Host()
    forbidden.cacheControl = 'private, no-store'
    await expect(forbidden.run('install')).rejects.toThrow('Not a build file')
    expect(forbidden.paths()).toEqual([])
  })

  it('leaves everything outside the list to the browser', async () => {
    const urls = [
      '/api/v1/session',
      '/api/v1/files/x/chunks/0',
      '/sw.js',
      '/manifest.json',
      '/assets/unknown.js',
      `${ENTRY}?x=1`,
      'https://other.example/boot.css',
      `blob:${ORIGIN}/123`,
    ]
    for (const url of urls) expect(await host.request(url), url).toBeNull()
    for (const url of ['/api/v1/x', '/s/abc', '/S/abc', '/healthz', '/boot.css']) {
      expect(await host.request(url, navigate), url).toBeNull()
    }
    expect(await host.request(ENTRY, { method: 'POST' })).toBeNull()
  })

  it('uses the cached shell only when offline and stores no address', async () => {
    host.files['/index.html'] = 'new shell'
    host.files['/files/abc'] = 'live page'
    const before = host.paths()
    expect(await host.request('/files/abc?q=secret#fragment', navigate)).toBe('live page')
    host.online = false
    expect(await host.request('/files/abc?q=secret#fragment', navigate)).toBe('shell')
    expect(host.paths()).toEqual(before)
  })

  it('stores rarely used files on first use', async () => {
    expect(await host.request('/assets/map-1.bcmap')).toBe('map')
    expect(host.paths()).toContain('/assets/map-1.bcmap')
    host.online = false
    expect(await host.request('/assets/map-1.bcmap')).toBe('map')
    expect(await host.request(ENTRY)).toBe('entry')
  })

  it('still answers when the storage is full', async () => {
    host.full = true
    expect(await host.request('/assets/map-1.bcmap')).toBe('map')
  })

  it('prefers the network for files whose name does not change', async () => {
    host.files['/boot.css'] = 'new css'
    expect(await host.request('/boot.css')).toBe('new css')
    host.online = false
    expect(await host.request('/boot.css')).toBe('css')
  })

  it('removes only its own old caches', async () => {
    host.stores.set('pavilion-static-v1', new Map())
    host.stores.set('other', new Map())
    await host.run('activate')
    expect([...host.stores.keys()].sort()).toEqual(['other', 'pavilion-static-v2'])
  })
})
