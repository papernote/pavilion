import { useCallback, useEffect, useRef, useState } from 'react'
import { chooseSave, type Downloadable } from '@/features/downloads/targets'
import { describeError } from '@/features/files/errors'

export type DirectDownload =
  | { status: 'idle' }
  | { status: 'running'; received: number; size: number; waiting: boolean }
  | { status: 'done' }
  | { status: 'failed'; message: string }

/** Downloads one file or archive outside the transfer list, which exists only with an open session. */
export function useDirectDownload() {
  const [state, setState] = useState<DirectDownload>({ status: 'idle' })
  const controller = useRef<AbortController | null>(null)

  const mounted = useRef(false)

  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
      controller.current?.abort()
    }
  }, [])

  const start = useCallback(async (file: Downloadable) => {
    const current = new AbortController()
    const { signal } = current
    const isCurrent = () => mounted.current && !signal.aborted
    let received = 0
    let waiting = false
    const show = () => {
      if (isCurrent()) setState({ status: 'running', received, size: file.size, waiting })
    }
    try {
      const save = await chooseSave(file)
      // A running download continues when the user cancels the choice of a place for the next one.
      if (!save || !isCurrent()) return
      controller.current?.abort()
      controller.current = current
      show()
      await save(file, {
        signal,
        onProgress: (bytes) => {
          received = bytes
          show()
        },
        onWaiting: (isWaiting) => {
          waiting = isWaiting
          show()
        },
      })
      if (isCurrent()) setState({ status: 'done' })
    } catch (error) {
      if (isCurrent()) setState({ status: 'failed', message: describeError(error) })
    }
  }, [])

  const cancel = useCallback(() => {
    controller.current?.abort()
    setState({ status: 'idle' })
  }, [])

  return { state, start, cancel }
}
