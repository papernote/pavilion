import Alert from '@mui/material/Alert'
import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import TextField from '@mui/material/TextField'
import Typography from '@mui/material/Typography'
import { useState } from 'react'
import { useNotify } from '@/components/common/notifications'
import { FileIcon } from '@/components/files/FileIcon'
import { RightPanel } from '@/components/layout/RightPanel'
import { describeError, UserError } from '@/features/files/errors'
import { fileType } from '@/features/files/fileType'
import type { FileItem, ReadableItem } from '@/features/files/item'
import { setDescription } from '@/features/files/operations'
import { remoteFile } from '@/features/files/remoteFile'
import { type Translate, useT } from '@/i18n'
import { formatBytes } from '@/utils/formatBytes'
import { formatDateTime } from '@/utils/formatDate'
import { PreviewContent } from './PreviewContent'

const MAX_DESCRIPTION = 5000

type Describe = (item: ReadableItem, description: string) => Promise<unknown>

function DescriptionEditor({ item, onDescribe }: { item: ReadableItem; onDescribe: Describe }) {
  const t = useT()
  const notify = useNotify()
  const saved = item.meta.description ?? ''
  /** The base is the version that the user started from; without one, saving replaces the version on screen. */
  const [draft, setDraft] = useState<{ text: string; base: ReadableItem | null } | null>(null)
  const [busy, setBusy] = useState(false)
  const text = draft?.text ?? saved

  const save = async () => {
    setBusy(true)
    try {
      await onDescribe(draft?.base ?? item, text.trim())
      setDraft(null)
    } catch (error) {
      if (error instanceof UserError) setDraft({ text, base: null })
      notify({ message: describeError(error), severity: 'error' })
    } finally {
      setBusy(false)
    }
  }

  return (
    <Box>
      <TextField
        label={t('preview.description')}
        value={text}
        onChange={(event) => setDraft({ text: event.target.value, base: draft?.base ?? item })}
        multiline
        minRows={2}
        maxRows={8}
        fullWidth
        size="small"
        disabled={busy}
        slotProps={{ htmlInput: { maxLength: MAX_DESCRIPTION } }}
      />
      {draft !== null && draft.text !== saved && (
        <Box sx={{ display: 'flex', justifyContent: 'flex-end', gap: 1, mt: 1 }}>
          <Button color="inherit" onClick={() => setDraft(null)} disabled={busy}>
            {t('common.cancel')}
          </Button>
          <Button variant="contained" onClick={() => void save()} loading={busy}>
            {t('common.save')}
          </Button>
        </Box>
      )}
    </Box>
  )
}

const problems = { damaged: 'preview.damaged', unsupported: 'preview.unsupported' } as const

interface DetailsPanelProps {
  item: FileItem | null
  location?: string | undefined
  timeLeft?: string | undefined
  isTrash: boolean
  /** False while the full-screen viewer shows the same file. */
  showPreview: boolean
  onOpen: (item: FileItem) => void
  onClose: () => void
  /** Replaces how a description is stored, for example inside a vault. */
  onDescribe?: Describe
}

function factsOf(t: Translate, item: FileItem, location: string | undefined, timeLeft: string | undefined): [string, string][] {
  const facts: [string, string][] = [[t('files.columnType'), fileType(item).label]]
  if (item.size !== null) facts.push([t('files.columnSize'), formatBytes(item.size)])
  facts.push(
    [t('files.columnModified'), formatDateTime(item.modified)],
    [t('preview.added'), formatDateTime(item.node.created_at)],
  )
  if (item.node.trashed_at !== null) facts.push([t('preview.deleted'), formatDateTime(item.node.trashed_at)])
  if (timeLeft !== undefined) facts.push([t('files.timeLeft'), timeLeft])
  if (location !== undefined) facts.push([t('preview.location'), location])
  return facts
}

export function DetailsPanel({ item, location, timeLeft, isTrash, showPreview, onOpen, onClose, onDescribe = setDescription }: DetailsPanelProps) {
  const t = useT()
  const file = item?.readable ? remoteFile(item) : null
  return (
    <RightPanel open={item !== null} onClose={onClose} title={item?.label ?? t('files.details')}>
      {item && (
        <Box sx={{ display: 'grid', gap: 2.5, gridTemplateColumns: 'minmax(0, 1fr)' }}>
          {file && item.readable && showPreview ? (
            <PreviewContent key={item.id} file={file} item={item} size="panel" />
          ) : (
            <Box sx={{ display: 'grid', placeItems: 'center', height: 160 }}>
              <FileIcon item={item} size={72} />
            </Box>
          )}
          {!item.readable && (
            <Alert severity="error" variant="outlined">
              {t(problems[item.problem])}
            </Alert>
          )}
          {item.readable && (item.kind === 'file' || !isTrash) && (
            <Button variant="outlined" color="inherit" fullWidth onClick={() => onOpen(item)}>
              {t('common.open')}
            </Button>
          )}
          <Box component="dl" sx={{ display: 'grid', gridTemplateColumns: 'auto minmax(0, 1fr)', columnGap: 2, rowGap: 0.75, m: 0 }}>
            {factsOf(t, item, location, timeLeft).map(([label, value]) => (
              <Box key={label} sx={{ display: 'contents' }}>
                <Typography component="dt" variant="caption" sx={{ color: 'text.secondary' }}>
                  {label}
                </Typography>
                <Typography component="dd" variant="caption" sx={{ m: 0, textAlign: 'right', overflowWrap: 'anywhere' }}>
                  {value}
                </Typography>
              </Box>
            ))}
          </Box>
          {item.readable && !isTrash && <DescriptionEditor key={`description-${item.id}`} item={item} onDescribe={onDescribe} />}
        </Box>
      )}
    </RightPanel>
  )
}
