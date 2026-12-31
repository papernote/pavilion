import ShareIcon from '@mui/icons-material/PersonAddOutlined'
import { type ReactNode, useMemo, useState } from 'react'
import { ShareDialog } from '@/components/sharing/ShareDialog'
import { type FileActionExtension, FileActionExtensionsContext } from '@/features/files/actionExtensions'
import type { FileItem } from '@/features/files/item'
import { useT } from '@/i18n'
import { canShare } from './collectItems'
import { useShareUpdater } from './useShareUpdater'

export function ShareLayer({ children }: { children: ReactNode }) {
  const t = useT()
  const [items, setItems] = useState<readonly FileItem[] | null>(null)
  useShareUpdater()
  const extensions = useMemo<FileActionExtension[]>(
    () => [
      {
        id: 'share',
        label: t('sharing.share'),
        icon: <ShareIcon fontSize="small" />,
        isAvailable: canShare,
        onSelect: setItems,
      },
    ],
    [t],
  )
  return (
    <FileActionExtensionsContext value={extensions}>
      {children}
      {items && <ShareDialog items={items} onClose={() => setItems(null)} />}
    </FileActionExtensionsContext>
  )
}
