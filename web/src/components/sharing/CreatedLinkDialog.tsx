import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import { useState } from 'react'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { ResponsiveDialog } from '@/components/common/ResponsiveDialog'
import { SecretDisplay } from '@/components/common/SecretDisplay'
import { useT } from '@/i18n'

export interface CreatedLink {
  link: string
  password: string | null
}

export function CreatedLinkDialog({ link, password, onClose }: CreatedLink & { onClose: () => void }) {
  const t = useT()
  const [copied, setCopied] = useState(false)
  const [leaving, setLeaving] = useState(false)
  const close = () => (copied ? onClose() : setLeaving(true))
  return (
    <>
      <ResponsiveDialog
        open
        onClose={close}
        maxWidth="sm"
        title={t('sharing.linkReady')}
        actions={
          <Button variant="contained" onClick={close}>
            {t('common.done')}
          </Button>
        }
      >
        <Stack spacing={2}>
          <SecretDisplay label={t('sharing.publicLink')} value={link} onCopied={() => setCopied(true)} />
          {password !== null && <SecretDisplay label={t('sharing.linkPassword')} value={password} />}
          <Alert severity="info" variant="outlined">
            {t(password !== null ? 'sharing.linkCopyNowPassword' : 'sharing.linkCopyNow')}
          </Alert>
        </Stack>
      </ResponsiveDialog>
      <ConfirmDialog
        open={leaving}
        title={t('sharing.linkNotCopied')}
        description={t('sharing.linkNotCopiedHint')}
        confirmLabel={t('sharing.closeAnyway')}
        cancelLabel={t('sharing.goBack')}
        destructive
        onConfirm={onClose}
        onClose={() => setLeaving(false)}
      />
    </>
  )
}
