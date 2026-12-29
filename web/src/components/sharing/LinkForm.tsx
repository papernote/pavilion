import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import { type SubmitEvent, useState } from 'react'
import type { ReadableItem } from '@/features/files/item'
import { createLink } from '@/features/sharing/createShare'
import { defaultExpiry, expiryProblem, expiryTime } from '@/features/sharing/expiry'
import { useAction } from '@/hooks/useAction'
import { useT } from '@/i18n'
import { ApiError } from '@/services/api/client'
import type { LinkPolicy } from '@/services/api/types'
import { ExpiryField } from './ExpiryField'

interface LinkFormProps {
  items: readonly ReadableItem[]
  policy: LinkPolicy
  onCreated: (link: string) => void
  /** The server refused the request because its policy changed in the meantime. */
  onPolicyChanged: () => void
  onBusy: (busy: boolean) => void
}

function CreateForm({ items, policy, onCreated, onPolicyChanged, onBusy, action }: LinkFormProps & { action: ReturnType<typeof useAction> }) {
  const t = useT()
  const { busy, run } = action
  const maxDays = policy.max_ttl_days
  const [expiry, setExpiry] = useState(() => defaultExpiry(7, maxDays))
  const [submitted, setSubmitted] = useState(false)
  const problem = expiryProblem(expiry, maxDays)

  const submit = (event: SubmitEvent) => {
    event.preventDefault()
    setSubmitted(true)
    if (busy || problem) return
    onBusy(true)
    void run(
      async () => {
        try {
          onCreated(await createLink(items, expiryTime(expiry)))
        } catch (cause) {
          if (cause instanceof ApiError && (cause.code === 'forbidden' || cause.code === 'bad_request')) onPolicyChanged()
          throw cause
        }
      },
      {
        forbidden: t('sharing.linksNotAllowed'),
        bad_request: t(maxDays > 0 ? 'sharing.linkExpiryRefused' : 'sharing.linkRefused'),
        not_found: t('sharing.itemGone'),
        conflict: t('sharing.itemInTrash'),
      },
    ).finally(() => onBusy(false))
  }

  return (
    <Stack component="form" noValidate onSubmit={submit} spacing={2}>
      <Typography variant="body2" sx={{ color: 'text.secondary' }}>
        {t('sharing.linkRights', { count: items.length })}
      </Typography>
      <ExpiryField value={expiry} onChange={setExpiry} maxDays={maxDays} problem={submitted ? problem : null} />
      <Button type="submit" variant="contained" loading={busy} sx={{ alignSelf: 'flex-start' }}>
        {t('sharing.createLink')}
      </Button>
    </Stack>
  )
}

export function LinkForm(props: LinkFormProps) {
  const t = useT()
  const { policy } = props
  const action = useAction()
  return (
    <Stack spacing={2}>
      {policy.enabled ? (
        <CreateForm key={policy.max_ttl_days} {...props} action={action} />
      ) : (
        <Alert severity="info" variant="outlined">
          {t('sharing.linksOff')}
        </Alert>
      )}
      {action.error && (
        <Alert severity="error" variant="outlined">
          {action.error}
        </Alert>
      )}
    </Stack>
  )
}
