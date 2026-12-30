// An import statement would turn this classic script into a module.
type StagedChunk = import('../services/crypto/store').StagedChunk
type StagedUpload = import('../services/crypto/store').StagedUpload

/** Injected by build/serviceWorker.ts; integrity values by path for every file of this build. */
declare const BUILD: {
  version: string
  /** Stored during installation. */
  precache: Record<string, string>
  /** Stored on first use, such as fonts for rare scripts and PDF data. */
  onDemand: Record<string, string>
}

/** Missing in the types of TypeScript, because only Chromium has it. */
interface SyncEvent extends ExtendableEvent {
  readonly tag: string
}

const worker = self as unknown as ServiceWorkerGlobalScope
const CACHE_PREFIX = 'pavilion-static-'
const CACHE = CACHE_PREFIX + BUILD.version
const SHELL = '/index.html'
const files = new Map([...Object.entries(BUILD.precache), ...Object.entries(BUILD.onDemand)])

/** Loads exactly the file of this build; any other content fails the integrity check. */
async function download(path: string): Promise<Response> {
  const response = await fetch(
    new Request(path, { integrity: files.get(path) ?? '', credentials: 'omit', cache: 'no-cache' }),
  )
  const forbidden = (response.headers.get('Cache-Control') ?? '').includes('no-store')
  if (!response.ok || response.redirected || response.type !== 'basic' || forbidden) {
    throw new Error(`Not a build file: ${path}`)
  }
  return response
}

async function install(): Promise<void> {
  const cache = await caches.open(CACHE)
  await Promise.all(Object.keys(BUILD.precache).map(async (path) => cache.put(path, await download(path))))
}

async function activate(): Promise<void> {
  const names = await caches.keys()
  const outdated = names.filter((name) => name.startsWith(CACHE_PREFIX) && name !== CACHE)
  await Promise.all(outdated.map((name) => caches.delete(name)))
  await worker.clients.claim()
}

async function cached(path: string): Promise<Response | undefined> {
  const cache = await caches.open(CACHE)
  return cache.match(path, { ignoreVary: true })
}

async function cacheFirst(path: string, request: Request): Promise<Response> {
  const stored = await cached(path)
  if (stored) return stored
  let response: Response
  try {
    response = await download(path)
  } catch {
    return fetch(request)
  }
  try {
    const cache = await caches.open(CACHE)
    await cache.put(path, response.clone())
  } catch {
    // The file is still usable when the storage is full.
  }
  return response
}

async function networkFirst(path: string, request: Request): Promise<Response> {
  try {
    return await fetch(request)
  } catch (error) {
    const stored = await cached(path)
    if (stored) return stored
    throw error
  }
}

const result = <T>(request: IDBRequest<T>) =>
  new Promise<T>((resolve, reject) => {
    request.onsuccess = () => resolve(request.result)
    request.onerror = () => reject(request.error ?? new Error('Database request failed'))
  })

function openDatabase(): Promise<IDBDatabase> {
  const opening = indexedDB.open('pavilion-keys')
  // Only KeyStore may create the database, because an empty one would break it.
  opening.onupgradeneeded = () => opening.transaction?.abort()
  return result(opening)
}

/** Returns null when the server refuses for good, and throws when a later attempt may work. */
async function callApi(path: string, init: RequestInit = {}): Promise<Response | null> {
  const response = await fetch(`/api/v1${path}`, { cache: 'no-store', redirect: 'error', ...init })
  if (response.ok) return response
  if (response.status >= 500 || [401, 408, 429].includes(response.status)) throw new Error(`Status ${response.status}`)
  return null
}

const toHex = (bytes: Uint8Array) => Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('')

async function sendUpload(database: IDBDatabase, { userId, contentId, chunkCount, commit }: StagedUpload, csrf: string) {
  const path = `/uploads/${contentId}`
  const upload = await callApi(path)
  if (!upload) return
  const { received } = (await upload.json()) as { received: number[] }
  const known = new Set(received)
  for (let index = 0; index < chunkCount; index++) {
    if (known.has(index)) continue
    const key = [userId, contentId, index]
    const chunk = await result(
      database.transaction('stagedChunks').objectStore('stagedChunks').get(key) as IDBRequest<StagedChunk | undefined>,
    )
    if (!chunk) return
    const headers = { 'Content-Type': 'application/octet-stream', 'X-CSRF-Token': csrf, 'X-Chunk-SHA256': toHex(chunk.hash) }
    if (!(await callApi(`${path}/chunks/${index}`, { method: 'PUT', headers, body: chunk.record }))) return
  }
  const headers = { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf }
  await callApi(`${path}/commit`, { method: 'POST', headers, body: commit })
}

/** The page removes the rest of a finished upload when it opens next, and offers to resume a refused one. */
async function unstage(database: IDBDatabase, { userId, contentId }: StagedUpload) {
  const key = [userId, contentId]
  const transaction = database.transaction(['staged', 'stagedChunks'], 'readwrite')
  await Promise.all([
    result(transaction.objectStore('staged').delete(key)),
    result(transaction.objectStore('stagedChunks').delete(IDBKeyRange.bound(key, [...key, []]))),
  ])
}

/** Sends what the page has sealed; a rejection makes the browser try again later. */
async function continueUploads(): Promise<void> {
  const response = await fetch('/api/v1/session', { cache: 'no-store' })
  // The page asks again after the next sign-in.
  if (response.status === 401) return
  if (!response.ok) throw new Error(`Status ${response.status}`)
  const { user, csrf_token: csrf } = (await response.json()) as { user: { id: string }; csrf_token: string }
  const database = await openDatabase()
  try {
    const staged = () => database.transaction('staged').objectStore('staged')
    const uploads = await result(staged().getAll(IDBKeyRange.bound([user.id], [user.id, []])) as IDBRequest<StagedUpload[]>)
    for (const { contentId } of uploads) {
      // Waits for the page, which holds this lock while it uploads the file itself.
      await navigator.locks.request(`pavilion-upload-${contentId}`, async () => {
        const upload = await result(staged().get([user.id, contentId]) as IDBRequest<StagedUpload | undefined>)
        if (!upload) return
        await sendUpload(database, upload, csrf)
        await unstage(database, upload)
      })
    }
  } finally {
    database.close()
  }
  for (const client of await worker.clients.matchAll()) client.postMessage('uploads-finished')
}

let deliverShare: ((client: Client) => void) | null = null

/** Keeps shared files in memory until the page asks for them, so that they are never stored unencrypted. */
function receiveShare(event: FetchEvent) {
  const files = event.request.formData().then((data) => data.getAll('files').filter((entry) => typeof entry !== 'string'))
  event.respondWith(Response.redirect(`${worker.location.origin}/files?shared`, 303))
  event.waitUntil(
    new Promise<void>((resolve) => {
      deliverShare = (client) => resolve(files.then((sharedFiles) => client.postMessage({ sharedFiles })))
    }),
  )
}

const isAppPage = (path: string) => !/^\/(?:api|s|healthz)(?:\/|$)/i.test(path) && !files.has(path)

worker.addEventListener('install', (event) => event.waitUntil(install()))
worker.addEventListener('activate', (event) => event.waitUntil(activate()))

worker.addEventListener('fetch', (event) => {
  const { request } = event
  const { origin, pathname, search } = new URL(request.url)
  if (origin !== worker.location.origin) return
  if (request.method === 'POST' && pathname === '/share-target') receiveShare(event)
  if (request.method !== 'GET') return
  if (request.mode === 'navigate') {
    if (isAppPage(pathname)) event.respondWith(networkFirst(SHELL, request))
    return
  }
  if (search !== '' || !files.has(pathname) || pathname === SHELL) return
  // Only names below /assets/ change with their content.
  const respond = pathname.startsWith('/assets/') ? cacheFirst : networkFirst
  event.respondWith(respond(pathname, request))
})

worker.addEventListener('sync', (event) => {
  if ((event as SyncEvent).tag === 'uploads') (event as SyncEvent).waitUntil(continueUploads())
})

worker.addEventListener('message', ({ data, source }) => {
  if (data !== 'share-ready' || !source) return
  deliverShare?.(source as Client)
  deliverShare = null
})

// Never call skipWaiting: during a page load it can leave the next navigation in Chromium hanging.
