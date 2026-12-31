import type { Bytes } from '@/services/crypto'

const BASE = '/api/v1'

/** File contents have no limit, because a chunk may take long on a slow connection. */
const JSON_TIMEOUT = 60_000

const SERVER_CODES = [
  'bad_request',
  'unauthorized',
  'forbidden',
  'device_required',
  'totp_required',
  'totp_invalid',
  'csrf',
  'external_api_disabled',
  'insufficient_scope',
  'not_found',
  'conflict',
  'gone',
  'too_large',
  'quota_exceeded',
  'rate_limited',
  'server_full',
  'internal',
] as const

type ServerCode = (typeof SERVER_CODES)[number]

export type ApiErrorCode =
  | ServerCode
  /** The server could not be reached or the answer was lost; status is 0. */
  | 'network'
  /** The answer did not come from Pavilion, for example from a proxy. */
  | 'invalid_response'

export class ApiError extends Error {
  override name = 'ApiError'
  readonly status: number
  readonly code: ApiErrorCode
  /** Seconds, only for rate_limited. */
  readonly retryAfter: number | null

  constructor(status: number, code: ApiErrorCode, message: string, retryAfter: number | null = null) {
    super(message)
    this.status = status
    this.code = code
    this.retryAfter = retryAfter
  }
}

/** True when a write may have been applied although the request failed; a full server rolls it back. */
export function isOutcomeUnknown(error: unknown): boolean {
  if (!(error instanceof ApiError) || error.code === 'server_full') return false
  return error.status === 0 || error.status >= 500 || error.status < 400
}

export interface RequestOptions {
  signal?: AbortSignal
  query?: Record<string, string | number | boolean | undefined>
  headers?: Record<string, string>
  /** Set where 401 means a rejected credential instead of an ended session. */
  credentialCheck?: boolean
  /** Milliseconds until a JSON request counts as lost. */
  timeout?: number
}

type AccessLoss = 'unauthorized' | 'device_required' | 'csrf'
type AccessLossListener = (loss: AccessLoss) => void

let csrfToken: string | null = null
const listeners = new Set<AccessLossListener>()

export function setCsrfToken(token: string | null): void {
  csrfToken = token
}

/** Called when any request shows that the session or the device lost its access. */
export function onAccessLost(listener: AccessLossListener): () => void {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

function buildUrl(path: string, query: RequestOptions['query']): string {
  const params = new URLSearchParams()
  for (const [name, value] of Object.entries(query ?? {})) {
    if (value !== undefined) params.set(name, String(value))
  }
  const search = params.toString()
  return `${BASE}${path}${search ? `?${search}` : ''}`
}

const networkError = () =>
  new ApiError(0, 'network', 'The server could not be reached. Check your connection and try again.')

async function readBody<T>(read: () => Promise<T>, signal: AbortSignal | undefined): Promise<T> {
  try {
    return await read()
  } catch {
    signal?.throwIfAborted()
    throw networkError()
  }
}

function parseError(response: Response, text: string): ApiError {
  let detail: { code?: unknown; message?: unknown } | undefined
  try {
    detail = (JSON.parse(text) as { error?: typeof detail } | null)?.error
  } catch {
    detail = undefined
  }
  const code = SERVER_CODES.find((known) => known === detail?.code)
  if (!code || typeof detail?.message !== 'string') {
    return new ApiError(response.status, 'invalid_response', `Unexpected answer from the server (${response.status}).`)
  }
  const retryAfter = Number.parseInt(response.headers.get('Retry-After') ?? '', 10)
  return new ApiError(
    response.status,
    code,
    detail.message,
    Number.isNaN(retryAfter) ? null : retryAfter,
  )
}

function reportAccessLoss(error: ApiError, credentialCheck: boolean): void {
  const { code } = error
  const lost = code === 'unauthorized' ? !credentialCheck : code === 'device_required' || code === 'csrf'
  if (lost) listeners.forEach((listener) => listener(code as AccessLoss))
}

async function send(
  method: string,
  path: string,
  body: BodyInit | undefined,
  { signal, query, headers, credentialCheck = false }: RequestOptions,
): Promise<Response> {
  signal?.throwIfAborted()
  // Public links belong to strangers, so the server must not learn who opens them.
  const isPublic = path.startsWith('/public/')
  const requestHeaders = new Headers(headers)
  if (method !== 'GET' && csrfToken && !isPublic) requestHeaders.set('X-CSRF-Token', csrfToken)
  let response: Response
  try {
    response = await fetch(buildUrl(path, query), {
      method,
      body: body ?? null,
      headers: requestHeaders,
      signal: signal ?? null,
      credentials: isPublic ? 'omit' : 'same-origin',
      cache: 'no-store',
      redirect: 'error',
    })
  } catch {
    signal?.throwIfAborted()
    throw networkError()
  }
  if (response.ok) return response
  const error = parseError(response, await readBody(() => response.text(), signal))
  if (!isPublic) reportAccessLoss(error, credentialCheck)
  throw error
}

/** Aborts with a network error, so a write that ran out of time has an unknown outcome. */
async function withTimeout<T>(options: RequestOptions, work: (options: RequestOptions) => Promise<T>): Promise<T> {
  const { signal, timeout = JSON_TIMEOUT } = options
  signal?.throwIfAborted()
  const controller = new AbortController()
  const cancel = () => controller.abort(signal?.reason)
  signal?.addEventListener('abort', cancel)
  const timer = setTimeout(() => controller.abort(networkError()), timeout)
  try {
    return await work({ ...options, signal: controller.signal })
  } finally {
    clearTimeout(timer)
    signal?.removeEventListener('abort', cancel)
  }
}

const sendJson = <T>(method: string, path: string, body: unknown, options: RequestOptions = {}): Promise<T> =>
  withTimeout(options, (limited) => exchangeJson<T>(method, path, body, limited))

async function exchangeJson<T>(method: string, path: string, body: unknown, options: RequestOptions): Promise<T> {
  const headers = { Accept: 'application/json', ...options.headers }
  const response =
    body === undefined
      ? await send(method, path, undefined, { ...options, headers })
      : await send(method, path, JSON.stringify(body), {
          ...options,
          headers: { 'Content-Type': 'application/json', ...headers },
        })
  const text = await readBody(() => response.text(), options.signal)
  if (text === '') return undefined as T
  try {
    return JSON.parse(text) as T
  } catch {
    throw new ApiError(response.status, 'invalid_response', 'Unexpected answer from the server.')
  }
}

/** Paths are relative to /api/v1; aborted requests reject with the signal's reason. */
export const api = {
  get: <T>(path: string, options?: RequestOptions) => sendJson<T>('GET', path, undefined, options),
  post: <T = undefined>(path: string, body?: unknown, options?: RequestOptions) => sendJson<T>('POST', path, body, options),
  put: <T = undefined>(path: string, body: unknown, options?: RequestOptions) => sendJson<T>('PUT', path, body, options),
  patch: <T>(path: string, body: unknown, options?: RequestOptions) => sendJson<T>('PATCH', path, body, options),
  delete: (path: string, options?: RequestOptions) => sendJson<undefined>('DELETE', path, undefined, options),

  async putBytes(path: string, bytes: Bytes, options: RequestOptions = {}): Promise<void> {
    await send('PUT', path, bytes, {
      ...options,
      headers: { 'Content-Type': 'application/octet-stream', ...options.headers },
    })
  },

  async getBytes(path: string, options: RequestOptions = {}): Promise<Bytes> {
    const response = await send('GET', path, undefined, options)
    return new Uint8Array(await readBody(() => response.arrayBuffer(), options.signal))
  },
}
