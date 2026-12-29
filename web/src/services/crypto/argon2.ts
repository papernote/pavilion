import { argon2id } from 'hash-wasm'
import type { Bytes } from './bytes'
import { CryptoError } from './errors'

export interface Argon2Request {
  password: Bytes
  salt: Bytes
  m: number
  t: number
  p: number
}

export async function runArgon2id(request: Argon2Request): Promise<Bytes> {
  const master = await argon2id({
    password: request.password,
    salt: request.salt,
    memorySize: request.m,
    iterations: request.t,
    parallelism: request.p,
    hashLength: 32,
    outputType: 'binary',
  })
  return new Uint8Array(master)
}

export function argon2InWorker(request: Argon2Request): Promise<Bytes> {
  if (typeof Worker === 'undefined') return runArgon2id(request)
  return new Promise((resolve, reject) => {
    const worker = new Worker(new URL('./argon2.worker.ts', import.meta.url), { type: 'module' })
    const fail = () => {
      worker.terminate()
      reject(new CryptoError('Password derivation failed'))
    }
    worker.onerror = fail
    worker.onmessage = (event: MessageEvent<{ master?: Bytes }>) => {
      if (event.data.master) {
        worker.terminate()
        resolve(event.data.master)
      } else {
        fail()
      }
    }
    worker.postMessage(request)
  })
}
