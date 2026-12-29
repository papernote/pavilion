import { useEffect, useState } from 'react'
import { describeError } from '@/features/files/errors'
import type { RemoteFile } from '@/features/files/remoteFile'
import { loadPreview, previewSupport, type PreviewSize } from './loadPreview'

export type PreviewState =
  | { status: 'loading'; progress: number }
  | { status: 'unsupported'; reason: 'type' | 'size' }
  | { status: 'error'; message: string }
  | { status: 'text'; text: string; truncated: boolean }
  | { status: 'media'; kind: 'image' | 'audio' | 'video'; url: string }
  | { status: 'pdf'; blob: Blob }

interface Loaded {
  file: RemoteFile
  state: PreviewState
}

const loading: PreviewState = { status: 'loading', progress: 0 }

/** Loads the preview of one file and drops it, with its blob URL, as soon as another file is shown. */
export function usePreview(file: RemoteFile, size: PreviewSize): PreviewState & { retry: () => void } {
  const [loaded, setLoaded] = useState<Loaded | null>(null)
  const [attempt, setAttempt] = useState(0)
  const support = previewSupport(file, size)
  const { kind } = support

  useEffect(() => {
    if (!kind) return
    const controller = new AbortController()
    const { signal } = controller
    let url: string | null = null
    const show = (state: PreviewState) => {
      if (!signal.aborted) setLoaded({ file, state })
    }
    loadPreview(file, kind, signal, (bytes) => show({ status: 'loading', progress: file.size > 0 ? bytes / file.size : 0 }))
      .then((preview) => {
        if (signal.aborted) return
        if (preview.kind === 'text') {
          show({ status: 'text', text: preview.text, truncated: preview.truncated })
        } else if (preview.kind === 'pdf') {
          show({ status: 'pdf', blob: preview.blob })
        } else {
          url = URL.createObjectURL(preview.blob)
          show({ status: 'media', kind: preview.kind, url })
        }
      })
      .catch((error: unknown) => show({ status: 'error', message: describeError(error) }))
    return () => {
      controller.abort()
      if (url) URL.revokeObjectURL(url)
      setLoaded(null)
    }
  }, [file, kind, attempt])

  const retry = () => setAttempt((count) => count + 1)
  if (support.kind === null) return { status: 'unsupported', reason: support.reason, retry }
  return { ...(loaded?.file === file ? loaded.state : loading), retry }
}
