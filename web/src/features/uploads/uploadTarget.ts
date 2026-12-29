import { useEffect } from 'react'

export interface UploadTarget {
  /** Null stands for My Files. */
  folderId: string | null
  /** Null while the name of the folder is not known. */
  label: string | null
}

const root: UploadTarget = { folderId: null, label: null }

let current = root
const listeners = new Set<() => void>()

function change(target: UploadTarget) {
  current = target
  listeners.forEach((listener) => listener())
}

export const getUploadTarget = () => current

export function subscribeToUploadTarget(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

/** Dropped files go to this folder while the calling page is shown, and to My Files elsewhere. */
export function useUploadTarget(folderId: string | null, label: string | null) {
  useEffect(() => {
    change({ folderId, label })
    return () => change(root)
  }, [folderId, label])
}
