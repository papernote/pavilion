import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import { type SubmitEvent, useState } from 'react'
import { PasswordField } from '@/components/common/PasswordField'
import { SwitchRow } from '@/components/common/SwitchRow'
import { passwordProblem } from '@/features/auth/newPassword'
import { createLink } from '@/features/sharing/createShare'
import { defaultExpiry, expiryProblem, expiryTime } from '@/features/sharing/expiry'
import { shareUpdater } from '@/features/sharing/shareUpdates'
import { useAction } from '@/hooks/useAction'
import { useT } from '@/i18n'
import { ApiError } from '@/services/api/client'
import type { LinkPolicy } from '@/services/api/types'
import { checkLinkPassword, generateLinkPassword } from '@/services/crypto'
import type { CreatedLink } from './CreatedLinkDialog'
import { ExpiryRows } from './ExpiryField'
import type { SharedContents } from './PersonForm'
import { ShareFooter } from './ShareFooter'

interface LinkFormProps extends SharedContents {
  policy: LinkPolicy
  onCreated: (created: CreatedLink) => void
  /** The server refused the request because its policy changed in the meantime. */
  onPolicyChanged: () => void
  onBusy: (busy: boolean) => void
}

function CreateForm({ items, contents, updates, updatesRow, policy, onCreated, onPolicyChanged, onBusy, action }: LinkFormProps & { action: ReturnType<typeof useAction> }) {
  const t = useT()
  const { busy, run } = action
  const maxDays = policy.max_ttl_days
  const [expiry, setExpiry] = useState(() => defaultExpiry(7, maxDays))
  const [submitted, setSubmitted] = useState(false)
  const [hasPassword, setHasPassword] = useState(false)
  const [password, setPassword] = useState('')
  const problem = expiryProblem(expiry, maxDays)
  const passwordError = hasPassword ? passwordProblem(password, checkLinkPassword) : null

  const submit = (event: SubmitEvent) => {
    event.preventDefault()
    setSubmitted(true)
    if (busy || problem || passwordError) return
    onBusy(true)
    void run(
      async () => {
        try {
          const secret = hasPassword ? password : null
          const link = await createLink(items, expiryTime(expiry), { password: secret, updates })
          onCreated({ link, password: secret })
          if (updates) void shareUpdater.run().catch(() => undefined)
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
      <div>
        <ExpiryRows value={expiry} onChange={setExpiry} maxDays={maxDays} problem={submitted ? problem : null} disabled={busy} />
        {updatesRow}
        <SwitchRow label={t('sharing.linkPasswordProtect')} checked={hasPassword} disabled={busy} onChange={setHasPassword} />
      </div>
      {hasPassword && (
        <PasswordField
          size="small"
          label={t('sharing.linkPassword')}
          autoComplete="new-password"
          generate={generateLinkPassword}
          autoFocus
          disabled={busy}
          value={password}
          onValueChange={setPassword}
          error={submitted && passwordError !== null}
          helperText={(submitted && passwordError) || t('sharing.linkPasswordHint')}
        />
      )}
      <ShareFooter summary={`${contents} ${t('sharing.linkRights')}`}>
        <Button type="submit" variant="contained" loading={busy}>
          {t('sharing.createLink')}
        </Button>
      </ShareFooter>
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
