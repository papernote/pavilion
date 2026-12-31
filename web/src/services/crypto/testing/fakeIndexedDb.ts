type Key = string | number | Key[]
interface Range {
  lower: Key
  upper: Key
}
interface Waiter {
  resolve?: () => void
}

function rank(key: Key): number {
  if (typeof key === 'number') return 0
  return typeof key === 'string' ? 1 : 2
}

function compare(a: Key, b: Key): number {
  if (Array.isArray(a) && Array.isArray(b)) {
    for (let i = 0; i < Math.min(a.length, b.length); i++) {
      const order = compare(a[i] ?? [], b[i] ?? [])
      if (order !== 0) return order
    }
    return a.length - b.length
  }
  if (Array.isArray(a) || Array.isArray(b) || typeof a !== typeof b) return rank(a) - rank(b)
  return a < b ? -1 : a > b ? 1 : 0
}

const isRange = (query: Key | Range): query is Range =>
  typeof query === 'object' && !Array.isArray(query)

const matches = (key: Key, query: Key | Range) =>
  isRange(query)
    ? compare(key, query.lower) >= 0 && compare(key, query.upper) <= 0
    : compare(key, query) === 0

interface StoreData {
  keyPath: string | string[]
  rows: { key: Key; value: unknown }[]
}

/** Covers only what KeyStore uses: key paths, ranges, structured clones and rollback on abort. */
export class FakeIndexedDb {
  readonly stores = new Map<string, StoreData>()
  /** Set it after filling the stores by hand. */
  created = false

  private request(run: () => unknown, after?: () => void) {
    const request: Record<string, unknown> & Waiter = { error: null }
    setTimeout(() => {
      request.result = run()
      ;(request.onsuccess as (() => void) | undefined)?.()
      after?.()
    })
    return request
  }

  open() {
    const database = {
      createObjectStore: (name: string, { keyPath }: { keyPath: string | string[] }) =>
        this.stores.set(name, { keyPath, rows: [] }),
      transaction: () => this.transaction(),
      close: () => undefined,
    }
    const request = this.request(() => {
      request.result = database
      if (!this.created) (request.onupgradeneeded as (event: { oldVersion: number }) => void)({ oldVersion: 0 })
      this.created = true
      return database
    })
    return request
  }

  private transaction() {
    const snapshot = new Map(Array.from(this.stores, ([name, data]) => [name, [...data.rows]]))
    let pending = 0
    let finished = false
    const transaction: Record<string, unknown> = { error: null }
    const settle = () => {
      pending--
      setTimeout(() => {
        if (pending > 0 || finished) return
        finished = true
        ;(transaction.oncomplete as (() => void) | undefined)?.()
      })
    }
    const track = (run: () => unknown) => {
      pending++
      return this.request(run, settle)
    }
    transaction.abort = () => {
      if (finished) throw new Error('Transaction finished')
      finished = true
      for (const [name, rows] of snapshot) {
        const data = this.stores.get(name)
        if (data) data.rows = rows
      }
      ;(transaction.onabort as () => void)()
    }
    transaction.objectStore = (name: string) => {
      const data = this.stores.get(name)
      if (!data) throw new Error(`Unknown store ${name}`)
      return {
        get: (key: Key) =>
          track(() => structuredClone(data.rows.find((row) => matches(row.key, key))?.value)),
        getAll: (query?: Key | Range) =>
          track(() =>
            data.rows
              .filter((row) => query === undefined || matches(row.key, query))
              .sort((a, b) => compare(a.key, b.key))
              .map((row) => structuredClone(row.value)),
          ),
        put: (value: Record<string, Key>) => {
          const clone = structuredClone(value)
          const key = Array.isArray(data.keyPath)
            ? data.keyPath.map((part) => clone[part] ?? [])
            : (clone[data.keyPath] ?? [])
          return track(() => {
            data.rows = [
              ...data.rows.filter((row) => !matches(row.key, key)),
              { key, value: clone },
            ]
          })
        },
        delete: (query: Key | Range) =>
          track(() => {
            data.rows = data.rows.filter((row) => !matches(row.key, query))
          }),
      }
    }
    return transaction
  }
}

export const FakeKeyRange = {
  bound: (lower: Key, upper: Key): Range => ({ lower, upper }),
}
