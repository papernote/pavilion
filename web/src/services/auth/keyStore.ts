import { t } from '@/i18n'
import { CryptoError, KeyStore } from '@/services/crypto'

export class KeyStorageError extends Error {
  override name = 'KeyStorageError'
}

export async function withKeyStore<T>(work: (store: KeyStore) => Promise<T>): Promise<T> {
  let store: KeyStore | undefined
  try {
    store = await KeyStore.open()
    return await work(store)
  } catch (error) {
    if (error instanceof CryptoError) throw error
    throw new KeyStorageError(t('errors.keyStorage'), { cause: error })
  } finally {
    store?.close()
  }
}
