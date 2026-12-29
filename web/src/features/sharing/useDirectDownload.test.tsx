import { act, renderHook } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import * as targets from '@/features/downloads/targets'
import { useDirectDownload } from './useDirectDownload'

afterEach(() => vi.restoreAllMocks())

const file = { size: 100 } as targets.Downloadable

it('continues the running download when the next one is cancelled', async () => {
  let running: AbortSignal | undefined
  const choose = vi.spyOn(targets, 'chooseSave').mockResolvedValue((_file, { signal }) => {
    running = signal
    return new Promise(() => undefined)
  })
  const { result, unmount } = renderHook(() => useDirectDownload())
  await act(async () => {
    void result.current.start(file)
    await Promise.resolve()
  })
  expect(result.current.state.status).toBe('running')

  choose.mockResolvedValue(null)
  await act(() => result.current.start(file))
  expect(result.current.state.status).toBe('running')
  expect(running?.aborted).toBe(false)

  unmount()
  expect(running?.aborted).toBe(true)
})
