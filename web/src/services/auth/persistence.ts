/** Asks the browser not to evict the device key when storage runs low. */
export function requestPersistentStorage(): void {
  // Missing on insecure origins and in old browsers, although the type says otherwise.
  const storage = navigator.storage as StorageManager | undefined
  storage?.persist().catch(() => undefined)
}
