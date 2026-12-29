import Alert from '@mui/material/Alert'
import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import Checkbox from '@mui/material/Checkbox'
import FormControlLabel from '@mui/material/FormControlLabel'
import Stack from '@mui/material/Stack'
import TextField from '@mui/material/TextField'
import Typography from '@mui/material/Typography'
import { type SubmitEvent, useState } from 'react'
import { CodeGroups } from '@/components/common/CodeGroups'
import { ForeignText } from '@/components/common/ForeignText'
import { useNotify } from '@/components/common/notifications'
import type { ReadableItem } from '@/features/files/item'
import { findRecipient, type Recipient, shareWithUser } from '@/features/sharing/createShare'
import { type Expiry, expiryProblem, expiryTime } from '@/features/sharing/expiry'
import { useAction } from '@/hooks/useAction'
import { useT } from '@/i18n'
import { Trans } from '@/i18n/Trans'
import { cleanText } from '@/utils/foreignText'
import { ExpiryField } from './ExpiryField'

const NEVER: Expiry = { choice: 'never', date: '' }

interface PersonFormProps {
  items: readonly ReadableItem[]
  onShared: () => void
  onBusy: (busy: boolean) => void
}

export function PersonForm({ items, onShared, onBusy }: PersonFormProps) {
  const t = useT()
  const notify = useNotify()
  const { busy, error, setError, run } = useAction()
  const [username, setUsername] = useState('')
  const [recipient, setRecipient] = useState<Recipient | null>(null)
  const [compared, setCompared] = useState(false)
  const [expiry, setExpiry] = useState(NEVER)
  const [submitted, setSubmitted] = useState(false)
  const problem = expiryProblem(expiry)

  const reset = (name: string) => {
    setUsername(name)
    setRecipient(null)
    setCompared(false)
    setExpiry(NEVER)
    setSubmitted(false)
    setError(null)
  }

  const find = (event: SubmitEvent) => {
    event.preventDefault()
    if (busy) return
    setCompared(false)
    void run(async () => setRecipient(await findRecipient(username)), { not_found: t('sharing.userNotFound') })
  }

  const share = () => {
    setSubmitted(true)
    if (!recipient || !compared || problem) return
    onBusy(true)
    void run(
      async () => {
        await shareWithUser(items, recipient, expiryTime(expiry))
        notify(t('sharing.sharedWithDone', { name: cleanText(recipient.username) }))
        reset('')
        onShared()
      },
      {
        not_found: t('sharing.userOrItemGone'),
        conflict: t('sharing.itemInTrash'),
        bad_request: t('sharing.shareRefused'),
      },
    ).finally(() => onBusy(false))
  }

  return (
    <Stack spacing={2}>
      <Stack component="form" noValidate onSubmit={find} direction="row" spacing={1} sx={{ alignItems: 'center' }}>
        <TextField
          fullWidth
          size="small"
          label={t('common.username')}
          value={username}
          disabled={busy}
          onChange={(event) => reset(event.target.value)}
          autoComplete="off"
          slotProps={{ htmlInput: { autoCapitalize: 'none', spellCheck: false } }}
        />
        <Button type="submit" variant="outlined" color="inherit" loading={busy && !recipient} disabled={username.trim() === ''}>
          {t('sharing.find')}
        </Button>
      </Stack>
      {recipient && (
        <>
          <Box>
            <Typography variant="body2" sx={{ fontWeight: 550, mb: 1 }}>
              <Trans id="sharing.fingerprintOf" values={{ name: <ForeignText>{recipient.username}</ForeignText> }} />
            </Typography>
            <CodeGroups label={t('sharing.fingerprintOf', { name: cleanText(recipient.username) })} code={recipient.fingerprint} />
            <Typography variant="body2" sx={{ color: 'text.secondary', mt: 1 }}>
              <Trans id="sharing.askForCode" values={{ name: <ForeignText>{recipient.username}</ForeignText> }} />
            </Typography>
          </Box>
          <FormControlLabel
            control={<Checkbox checked={compared} disabled={busy} onChange={(event) => setCompared(event.target.checked)} />}
            label={<Trans id="sharing.codeCompared" values={{ name: <ForeignText>{recipient.username}</ForeignText> }} />}
          />
          <ExpiryField value={expiry} onChange={setExpiry} problem={submitted ? problem : null} />
          <Typography variant="caption" sx={{ color: 'text.secondary' }}>
            <Trans id="sharing.recipientRights" values={{ name: <ForeignText>{recipient.username}</ForeignText> }} />
          </Typography>
          <Button variant="contained" onClick={share} disabled={!compared} loading={busy} sx={{ alignSelf: 'flex-start' }}>
            <Trans id="sharing.shareWith" values={{ name: <ForeignText>{recipient.username}</ForeignText> }} />
          </Button>
        </>
      )}
      {error && (
        <Alert severity="error" variant="outlined">
          {error}
        </Alert>
      )}
    </Stack>
  )
}
