import Alert from '@mui/material/Alert'
import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import Checkbox from '@mui/material/Checkbox'
import FormControlLabel from '@mui/material/FormControlLabel'
import Stack from '@mui/material/Stack'
import TextField from '@mui/material/TextField'
import Typography from '@mui/material/Typography'
import { type ReactNode, type SubmitEvent, useState } from 'react'
import { CodeGroups } from '@/components/common/CodeGroups'
import { ForeignText } from '@/components/common/ForeignText'
import { useNotify } from '@/components/common/notifications'
import type { ReadableItem } from '@/features/files/item'
import { findRecipient, type Recipient, shareWithUser } from '@/features/sharing/createShare'
import { type Expiry, expiryProblem, expiryTime } from '@/features/sharing/expiry'
import { shareUpdater } from '@/features/sharing/shareUpdates'
import { useAction } from '@/hooks/useAction'
import { useT } from '@/i18n'
import { Trans } from '@/i18n/Trans'
import { cleanText } from '@/utils/foreignText'
import { ExpiryRows } from './ExpiryField'
import { ShareFooter } from './ShareFooter'

const NEVER: Expiry = { choice: 'never', date: '' }

/** What the share dialog hands to each of its forms. */
export interface SharedContents {
  items: readonly ReadableItem[]
  /** A sentence with the number of files, or empty for a single file. */
  contents: string
  /** Also shares files that come into the folders later. */
  updates: boolean
  updatesRow: ReactNode
}

interface PersonFormProps extends SharedContents {
  onShared: () => void
  onBusy: (busy: boolean) => void
}

export function PersonForm({ items, contents, updates, updatesRow, onShared, onBusy }: PersonFormProps) {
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
        await shareWithUser(items, recipient, expiryTime(expiry), updates)
        if (updates) void shareUpdater.run().catch(() => undefined)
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
          placeholder={t('common.username')}
          value={username}
          disabled={busy}
          onChange={(event) => reset(event.target.value)}
          autoComplete="off"
          slotProps={{ htmlInput: { 'aria-label': t('common.username'), autoCapitalize: 'none', spellCheck: false } }}
        />
        <Button type="submit" variant="outlined" color="inherit" loading={busy && !recipient}>
          {t('sharing.find')}
        </Button>
      </Stack>
      {recipient && (
        <>
          <Box>
            <Typography variant="body2" sx={{ mb: 1 }}>
              <Trans id="sharing.askForCode" values={{ name: <ForeignText>{recipient.username}</ForeignText> }} />
            </Typography>
            <CodeGroups label={t('sharing.fingerprintOf', { name: cleanText(recipient.username) })} code={recipient.fingerprint} />
            <FormControlLabel
              sx={{ mt: 1 }}
              control={<Checkbox checked={compared} disabled={busy} onChange={(event) => setCompared(event.target.checked)} />}
              label={<Trans id="sharing.codeCompared" values={{ name: <ForeignText>{recipient.username}</ForeignText> }} />}
              slotProps={{ typography: { variant: 'body2' } }}
            />
          </Box>
          <div>
            <ExpiryRows value={expiry} onChange={setExpiry} problem={submitted ? problem : null} disabled={busy} />
            {updatesRow}
          </div>
          <ShareFooter
            summary={
              <>
                {contents} <Trans id="sharing.recipientRights" values={{ name: <ForeignText>{recipient.username}</ForeignText> }} />
              </>
            }
          >
            <Button variant="contained" onClick={share} disabled={!compared} loading={busy}>
              <Trans id="sharing.shareWith" values={{ name: <ForeignText>{recipient.username}</ForeignText> }} />
            </Button>
          </ShareFooter>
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
