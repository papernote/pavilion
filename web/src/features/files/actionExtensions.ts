import { createContext, type ReactNode, use } from 'react'
import type { FileItem } from './item'

/** An action another feature adds to the menus and the selection toolbar, for example sharing. */
export interface FileActionExtension {
  id: string
  label: string
  icon: ReactNode
  /** Called for items outside the trash; the action is hidden when this returns false. */
  isAvailable: (items: readonly FileItem[]) => boolean
  onSelect: (items: readonly FileItem[]) => void
}

/** Keep the value stable; the provider belongs around the pages, for example in TransferLayer. */
export const FileActionExtensionsContext = createContext<readonly FileActionExtension[]>([])

export const useFileActionExtensions = () => use(FileActionExtensionsContext)
