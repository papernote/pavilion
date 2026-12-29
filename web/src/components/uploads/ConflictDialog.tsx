import Button from '@mui/material/Button'
import Checkbox from '@mui/material/Checkbox'
import FormControlLabel from '@mui/material/FormControlLabel'
import { useEffect, useRef, useState } from 'react'
import { ForeignText } from '@/components/common/ForeignText'
import { ResponsiveDialog } from '@/components/common/ResponsiveDialog'
import { type ConflictChoice, type UploadItem, uploadQueue } from '@/features/uploads/uploadQueue'
import { useT } from '@/i18n'
import { Trans } from '@/i18n/Trans'

/** A second click meant for the previous file must not answer for the next one. */
const CLICK_GUARD = 500

/** Asks what to do with one upload at a time. */
export function ConflictDialog({ uploads }: { uploads: readonly UploadItem[] }) {
  const current = uploads.find((upload) => upload.status === 'conflict')
  if (!current) return null
  const waiting = uploads.filter(({ batch, status }) => batch === current.batch && (status === 'conflict' || status === 'queued'))
  return <ConflictQuestion key={current.id} upload={current} others={waiting.length > 1} />
}

function ConflictQuestion({ upload, others }: { upload: UploadItem; others: boolean }) {
  const t = useT()
  const [forAll, setForAll] = useState(false)
  const shownAt = useRef(Infinity)
  useEffect(() => {
    shownAt.current = Date.now()
  }, [])

  const choose = (choice: ConflictChoice, all = others && forAll) => {
    if (Date.now() - shownAt.current >= CLICK_GUARD) uploadQueue.resolveConflict(upload.id, choice, all)
  }
  const canReplace = upload.conflict === 'file'
  return (
    <ResponsiveDialog
      open
      onClose={() => choose('skip', false)}
      title={
        <Trans
          id="transfers.alreadyExists"
          values={{ name: <ForeignText maxLength={255}>{upload.name ?? ''}</ForeignText> }}
        />
      }
      description={canReplace ? t('transfers.conflictFile') : t('transfers.conflictFolder')}
      actions={
        <>
          <Button color="inherit" onClick={() => choose('skip')}>
            {t('transfers.skip')}
          </Button>
          <Button color="inherit" onClick={() => choose('keep-both')} variant={canReplace ? 'text' : 'contained'}>
            {t('transfers.keepBoth')}
          </Button>
          {canReplace && (
            <Button variant="contained" onClick={() => choose('replace')}>
              {t('transfers.replace')}
            </Button>
          )}
        </>
      }
    >
      {others && (
        <FormControlLabel
          control={<Checkbox checked={forAll} onChange={(event) => setForAll(event.target.checked)} />}
          label={t('transfers.sameForAll')}
        />
      )}
    </ResponsiveDialog>
  )
}
