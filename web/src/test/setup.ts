import '@testing-library/jest-dom/vitest'
import { cleanup, configure } from '@testing-library/react'
import { afterEach, beforeEach } from 'vitest'
import { setVault } from '@/services/vault/session'
import { setViewport } from './utils'

configure({ asyncUtilTimeout: 5000 })
// Bun has a Worker of its own, which cannot load ours in tests.
Reflect.deleteProperty(globalThis, 'Worker')

beforeEach(() => setViewport('desktop'))

afterEach(() => {
  cleanup()
  setVault(null)
  localStorage.clear()
  document.documentElement.removeAttribute('data-color-scheme')
})
