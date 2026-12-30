import { createHash } from 'node:crypto'
import { runInNewContext } from 'node:vm'
import { beforeEach, describe, expect, it } from 'vitest'
import { FakeIndexedDb, FakeKeyRange } from '../src/services/crypto/testing/fakeIndexedDb.ts'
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
  readonly database = new FakeIndexedDb()
  readonly calls: { call: string; body: unknown; headers: unknown }[] = []
  readonly messages: unknown[] = []
  answers: Record<string, { status: number; json?: unknown }> = {}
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
      clients: { claim: () => Promise.resolve(), matchAll: () => Promise.resolve([this.client]) },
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
    runInNewContext(script, {
      self,
      caches,
      Request,
      Response,
      URL,
      indexedDB: this.database,
      IDBKeyRange: FakeKeyRange,
      navigator: { locks: { request: (_name: string, work: () => Promise<void>) => work() } },
      fetch: (request: FakeRequest | string, init?: RequestInit) =>
        typeof request === 'string' ? this.api(request, init) : this.fetch(request),
    })
  }

  private api(path: string, { method = 'GET', body, headers }: RequestInit = {}): Promise<Response> {
    this.calls.push({ call: `${method} ${path.replace('/api/v1', '')}`, body, headers })
    const { status, json } = this.answers[path.replace('/api/v1', '')] ?? { status: 204 }
    return Promise.resolve(new Response(json === undefined ? null : JSON.stringify(json), { status }))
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

  readonly client = { postMessage: (message: unknown) => this.messages.push(message) }

  paths = () =>[...(this.stores.get('pavilion-static-v2')?.keys() ?? [])].sort()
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

describe('background uploads', () => {
  const keys = { staged: ['userId', 'contentId'], stagedChunks: ['userId', 'contentId', 'index'] }

  beforeEach(() => {
    const rows = {
      staged: [{ userId: 'ada', contentId: 'c', chunkCount: 3, commit: '{"root":1}' }],
      stagedChunks: [0, 1, 2].map((index) => ({
        userId: 'ada',
        contentId: 'c',
        index,
        record: new Uint8Array([index]),
        hash: new Uint8Array([index, 255]),
      })),
    }
    for (const name of ['staged', 'stagedChunks'] as const) {
      const keyPath = keys[name]
      const entries = rows[name].map((value) => ({ key: keyPath.map((part) => Reflect.get(value, part) as string), value }))
      host.database.stores.set(name, { keyPath, rows: entries })
    }
    host.database.created = true
    host.answers = {
      '/session': { status: 200, json: { user: { id: 'ada' }, csrf_token: 'token' } },
      '/uploads/c': { status: 200, json: { received: [1] } },
    }
  })

  const sync = () => host.run('sync', { tag: 'uploads' })
  const left = () => [...host.database.stores.values()].map(({ rows }) => rows.length)

  it('sends only missing records, commits and tells the page', async () => {
    await sync()
    expect(host.calls.map(({ call }) => call)).toEqual([
      'GET /session',
      'GET /uploads/c',
      'PUT /uploads/c/chunks/0',
      'PUT /uploads/c/chunks/2',
      'POST /uploads/c/commit',
    ])
    expect(host.calls[3]?.headers).toMatchObject({ 'X-CSRF-Token': 'token', 'X-Chunk-SHA256': '02ff' })
    expect(host.calls[4]?.body).toBe('{"root":1}')
    expect(left()).toEqual([0, 0])
    expect(host.messages).toEqual(['uploads-finished'])
  })

  it('keeps everything for the next attempt when the server is not available', async () => {
    host.answers['/uploads/c/chunks/2'] = { status: 503 }
    await expect(sync()).rejects.toThrow('503')
    expect(left()).toEqual([1, 3])
  })

  it('gives up a refused upload and waits for a new sign-in without a session', async () => {
    host.answers['/session'] = { status: 401 }
    await sync()
    expect(left()).toEqual([1, 3])
    host.answers['/session'] = { status: 200, json: { user: { id: 'ada' }, csrf_token: 'token' } }
    host.answers['/uploads/c/chunks/0'] = { status: 413 }
    await sync()
    expect(host.calls.at(-1)?.call).toBe('PUT /uploads/c/chunks/0')
    expect(left()).toEqual([0, 0])
  })

  it('leaves the uploads of other users alone', async () => {
    host.answers['/session'] = { status: 200, json: { user: { id: 'eve' }, csrf_token: 'token' } }
    await sync()
    expect(host.calls).toHaveLength(1)
    expect(left()).toEqual([1, 3])
  })
})

describe('share target', () => {
  it('hands the files to the page that asks for them', async () => {
    const data = new FormData()
    data.append('files', new File(['x'], 'photo.jpg'))
    data.append('files', 'text')
    const answers: Response[] = []
    let done: Promise<unknown> = Promise.resolve()
    host.handlers.get('fetch')?.({
      request: { url: `${ORIGIN}/share-target`, method: 'POST', mode: 'navigate', formData: () => Promise.resolve(data) },
      respondWith: (response: Response) => answers.push(response),
      waitUntil: (work: Promise<unknown>) => (done = work),
    })
    expect(answers[0]?.status).toBe(303)
    expect(answers[0]?.headers.get('Location')).toBe(`${ORIGIN}/files?shared`)
    host.handlers.get('message')?.({ data: 'share-ready', source: host.client })
    await done
    expect(host.messages).toMatchObject([{ sharedFiles: [{ name: 'photo.jpg' }] }])
  })
})
