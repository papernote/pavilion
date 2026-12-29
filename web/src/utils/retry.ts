import { ApiError, isOutcomeUnknown } from '@/services/api/client'

export const retryDefaults = { attempts: 6, baseDelay: 1000, maxDelay: 30_000 }

export interface RetryOptions {
  signal?: AbortSignal
  attempts?: number
  /** Waits out rate limits for as long as they last; needs a signal to stop it. */
  patient?: boolean
  /** Reports true while the work waits for a connection or for its next attempt. */
  onWaiting?: (waiting: boolean) => void
}

export const isRetryable = (error: unknown) =>
  isOutcomeUnknown(error) || (error instanceof ApiError && error.code === 'rate_limited')

function wait(signal: AbortSignal | undefined, start: (done: () => void) => () => void): Promise<void> {
  return new Promise((resolve, reject) => {
    signal?.throwIfAborted()
    const abort = () => {
      stop()
      reject(signal?.reason as Error)
    }
    const stop = start(() => {
      signal?.removeEventListener('abort', abort)
      stop()
      resolve()
    })
    signal?.addEventListener('abort', abort, { once: true })
  })
}

const sleep = (ms: number, signal?: AbortSignal) =>
  wait(signal, (done) => {
    const timer = setTimeout(done, ms)
    return () => clearTimeout(timer)
  })

const online = (signal?: AbortSignal) =>
  wait(signal, (done) => {
    window.addEventListener('online', done)
    return () => window.removeEventListener('online', done)
  })

/** Only for requests that are safe to repeat with the same body. */
export async function withRetry<T>(work: () => Promise<T>, options: RetryOptions = {}): Promise<T> {
  const { signal, onWaiting, attempts = retryDefaults.attempts, patient = false } = options
  let attempt = 0
  for (;;) {
    try {
      return await work()
    } catch (error) {
      signal?.throwIfAborted()
      const limited = patient && error instanceof ApiError && error.code === 'rate_limited'
      if (!limited) attempt++
      if (!isRetryable(error) || attempt >= attempts) throw error
      onWaiting?.(true)
      try {
        if (!navigator.onLine) {
          await online(signal)
        } else {
          const retryAfter = error instanceof ApiError ? (error.retryAfter ?? 0) * 1000 : 0
          const backoff = Math.min(retryDefaults.baseDelay * 2 ** Math.max(attempt - 1, 0), retryDefaults.maxDelay)
          await sleep(Math.max(retryAfter, backoff * (0.75 + Math.random() / 2)), signal)
        }
      } finally {
        onWaiting?.(false)
      }
    }
  }
}
