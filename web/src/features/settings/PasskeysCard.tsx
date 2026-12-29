import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import TextField from '@mui/material/TextField'
import { useState } from 'react'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { ForeignText } from '@/components/common/ForeignText'
import { ResponsiveDialog } from '@/components/common/ResponsiveDialog'
import { SectionCard, SettingRow } from '@/components/common/SectionCard'
import { useAction } from '@/hooks/useAction'
import { useResource } from '@/hooks/useResource'
import { useT } from '@/i18n'
import { Trans } from '@/i18n/Trans'
import { api } from '@/services/api/client'
import type { Passkey } from '@/services/api/types'
import { confirmPassword } from '@/services/auth/credentials'
import { describeError } from '@/services/auth/errors'
import { addPasskey, passkeysSupported } from '@/services/auth/passkeys'
import { defaultDeviceName } from '@/services/auth/registration'
import { cleanText } from '@/utils/foreignText'
import { formatDateTime } from '@/utils/formatTime'
import { CurrentPassword } from './CurrentPassword'
import { ResourceList } from './ResourceList'

const loadPasskeys = (signal: AbortSignal) => api.get<{ passkeys: Passkey[] }>('/account/passkeys', { signal })

function AddPasskeyDialog({ onClose, onAdded }: { onClose: () => void; onAdded: () => void }) {
  const t = useT()
  const [name, setName] = useState(defaultDeviceName)
  const [password, setPassword] = useState('')
  const { busy, error, run } = useAction()

  const submit = () =>
    void run(async () => {
      await addPasskey(await confirmPassword(password), name.trim())
      onAdded()
      onClose()
    }, { forbidden: t('auth.noPasskeysHere') })

  return (
    <ResponsiveDialog
      open
      onClose={onClose}
      busy={busy}
      title={t('settings.addPasskeyTitle')}
      description={t('settings.addPasskeyHelp')}
      onSubmit={submit}
      actions={
        <>
          <Button color="inherit" disabled={busy} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" variant="contained" loading={busy} disabled={!name.trim() || !password}>
            {t('common.continue')}
          </Button>
        </>
      }
    >
      <Stack spacing={2} sx={{ pt: 1 }}>
        {error && (
          <Alert severity="error" variant="outlined">
            {error}
          </Alert>
        )}
        <TextField
          fullWidth
          required
          label={t('settings.passkeyName')}
          value={name}
          disabled={busy}
          onChange={(event) => setName(event.target.value)}
          slotProps={{ htmlInput: { maxLength: 64 } }}
        />
        <CurrentPassword value={password} onChange={setPassword} disabled={busy} autoFocus={false} />
      </Stack>
    </ResponsiveDialog>
  )
}

export function PasskeysCard() {
  const t = useT()
  const { data, error, reload } = useResource(loadPasskeys)
  const [adding, setAdding] = useState(false)
  const [removing, setRemoving] = useState<Passkey | null>(null)

  return (
    <SectionCard
      title={t('settings.passkeys')}
      description={t('settings.passkeysHelp')}
      actions={
        passkeysSupported() && (
          <Button variant="outlined" color="inherit" onClick={() => setAdding(true)}>
            {t('settings.addPasskey')}
          </Button>
        )
      }
    >
      <ResourceList
        items={data?.passkeys}
        error={error}
        onRetry={reload}
        emptyText={passkeysSupported() ? t('settings.noPasskeys') : t('settings.passkeysUnsupported')}
      >
        {(passkey) => (
          <SettingRow
            key={passkey.id}
            label={<ForeignText>{passkey.name}</ForeignText>}
            description={
              passkey.last_used_at === null
                ? t('settings.passkeyNeverUsed', { time: formatDateTime(passkey.created_at) })
                : t('settings.passkeyLastUsed', { time: formatDateTime(passkey.last_used_at) })
            }
            control={
              <Button
                color="error"
                aria-label={t('settings.removeItem', { name: cleanText(passkey.name) })}
                onClick={() => setRemoving(passkey)}
              >
                {t('common.remove')}
              </Button>
            }
          />
        )}
      </ResourceList>
      {adding && <AddPasskeyDialog onClose={() => setAdding(false)} onAdded={reload} />}
      <ConfirmDialog
        open={removing !== null}
        title={
          <Trans id="settings.removePasskeyTitle" values={{ name: <ForeignText>{removing?.name ?? ''}</ForeignText> }} />
        }
        description={t('settings.removePasskeyText')}
        confirmLabel={t('common.remove')}
        destructive
        onConfirm={async () => {
          if (!removing) return
          try {
            await api.delete(`/account/passkeys/${removing.id}`)
          } catch (cause) {
            throw new Error(describeError(cause), { cause })
          }
          reload()
        }}
        onClose={() => setRemoving(null)}
      />
    </SectionCard>
  )
}
