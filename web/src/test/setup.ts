import '@testing-library/jest-dom/vitest'
import { cleanup, configure } from '@testing-library/react'
import { afterEach, beforeEach } from 'vitest'
import { setVault } from '@/services/vault/session'
import { setViewport } from './utils'

configure({ asyncUtilTimeout: 5000 })

beforeEach(() => setViewport('desktop'))

afterEach(() => {
  cleanup()
  setVault(null)
  localStorage.clear()
  document.documentElement.removeAttribute('data-color-scheme')
})
