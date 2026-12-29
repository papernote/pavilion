/** Injected by build/serviceWorker.ts; integrity values by path for every file of this build. */
declare const BUILD: {
  version: string
  /** Stored during installation. */
  precache: Record<string, string>
  /** Stored on first use, such as fonts for rare scripts and PDF data. */
  onDemand: Record<string, string>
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

const isAppPage = (path: string) => !/^\/(?:api|s|healthz)(?:\/|$)/i.test(path) && !files.has(path)

worker.addEventListener('install', (event) => event.waitUntil(install()))
worker.addEventListener('activate', (event) => event.waitUntil(activate()))

worker.addEventListener('fetch', (event) => {
  const { request } = event
  if (request.method !== 'GET') return
  const { origin, pathname, search } = new URL(request.url)
  if (origin !== worker.location.origin) return
  if (request.mode === 'navigate') {
    if (isAppPage(pathname)) event.respondWith(networkFirst(SHELL, request))
    return
  }
  if (search !== '' || !files.has(pathname) || pathname === SHELL) return
  // Only names below /assets/ change with their content.
  const respond = pathname.startsWith('/assets/') ? cacheFirst : networkFirst
  event.respondWith(respond(pathname, request))
})

// Never call skipWaiting: during a page load it can leave the next navigation in Chromium hanging.
