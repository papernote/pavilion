import type { RemoteFile } from '@/features/files/remoteFile'
import type { Bytes } from '@/services/crypto'
import { Semaphore } from '@/utils/pool'
import { withRetry } from '@/utils/retry'

const MAX_REQUESTS = 6
const MAX_BYTES = 16 * 1024 * 1024
/** Later records are left to the read-ahead of the file itself. */
const RECORDS_PER_FILE = 3
/** A record also holds a 12 byte nonce and a 16 byte tag. */
const RECORD_OVERHEAD = 28

// Shared by all archives, so that several downloads together keep the limits.
const requests = new Semaphore(MAX_REQUESTS)
let bytesAhead = 0

interface Fetched {
  record: Promise<Bytes>
  cost: number
}

function costOf({ content, size, isPadded }: RemoteFile, index: number): number {
  const left = isPadded ? content.chunkSize : size - index * content.chunkSize
  return Math.max(0, Math.min(content.chunkSize, left)) + RECORD_OVERHEAD
}

/** Fetches the first encrypted records of the next files, whose checks still run when their turn comes. */
export class ReadAhead {
  private readonly fetched = new Map<string, Fetched>()
  private position = 0
  private index = 0
  private running = 0
  private readonly files: readonly RemoteFile[]
  private readonly signal: AbortSignal

  constructor(files: readonly RemoteFile[], signal: AbortSignal) {
    this.files = files
    this.signal = signal
  }

  /** Returns the file at this position with its fetched records, and goes on with the files after it. */
  open(position: number): RemoteFile {
    const file = this.files[position] as RemoteFile
    if (this.position < position) this.skipTo(position)
    this.fill()
    return {
      ...file,
      fetchChunk: (index, signal) =>
        // A failed record is taken as well, so a retry asks the server again.
        this.take(position, index) ?? this.fetchNow(file, position, index, signal),
    }
  }

  /** Forgets everything that no file has used; the signal must be aborted before. */
  close() {
    for (const { cost } of this.fetched.values()) bytesAhead -= cost
    this.fetched.clear()
  }

  private skipTo(position: number) {
    this.position = position
    this.index = 0
  }

  private fetchNow(file: RemoteFile, position: number, index: number, signal: AbortSignal): Promise<Bytes> {
    // The file reads on by itself, so nothing of it may be fetched twice.
    if (this.position === position) this.skipTo(position + 1)
    const record = requests.use(() => file.fetchChunk(index, signal), signal)
    this.fill()
    return record
  }

  private take(position: number, index: number): Promise<Bytes> | null {
    const key = `${position}/${index}`
    const known = this.fetched.get(key)
    if (!known) return null
    this.fetched.delete(key)
    bytesAhead -= known.cost
    this.fill()
    return known.record
  }

  private fill() {
    while (!this.signal.aborted && this.running < MAX_REQUESTS && this.position < this.files.length) {
      const { files, position, index } = this
      const file = files[position] as RemoteFile
      if (index >= Math.min(file.content.chunkCount, RECORDS_PER_FILE)) {
        this.skipTo(position + 1)
        continue
      }
      const cost = costOf(file, index)
      if (bytesAhead + cost > MAX_BYTES) return
      bytesAhead += cost
      this.index++
      this.fetched.set(`${position}/${index}`, { record: this.fetch(file, index), cost })
    }
  }

  private fetch(file: RemoteFile, index: number): Promise<Bytes> {
    const { signal } = this
    this.running++
    // Only a rate limit is waited out here; other failures belong to the file and are handled at its turn.
    const record = withRetry(() => requests.use(() => file.fetchChunk(index, signal), signal), { signal, attempts: 1, patient: true })
    const settle = () => {
      this.running--
      this.fill()
    }
    record.then(settle, settle)
    return record
  }
}
