import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import Checkbox from '@mui/material/Checkbox'
import FormControl from '@mui/material/FormControl'
import FormControlLabel from '@mui/material/FormControlLabel'
import FormGroup from '@mui/material/FormGroup'
import FormHelperText from '@mui/material/FormHelperText'
import FormLabel from '@mui/material/FormLabel'
import Stack from '@mui/material/Stack'
import TextField from '@mui/material/TextField'
import Typography from '@mui/material/Typography'
import { useState } from 'react'
import { ResponsiveDialog } from '@/components/common/ResponsiveDialog'
import { SecretDisplay } from '@/components/common/SecretDisplay'
import { ExpiryField } from '@/components/sharing/ExpiryField'
import { defaultExpiry, expiryProblem, expiryTime } from '@/features/sharing/expiry'
import { useAction } from '@/hooks/useAction'
import { useT } from '@/i18n'
import { api } from '@/services/api/client'
import type { CreatedToken, CreateTokenRequest, TokenScope } from '@/services/api/types'
import { CliInstructions } from './CliInstructions'
import { SCOPES } from './scopes'

interface CreateTokenDialogProps {
  onClose: () => void
  onCreated: () => void
}

export function CreateTokenDialog({ onClose, onCreated }: CreateTokenDialogProps) {
  const t = useT()
  const { busy, error, run } = useAction()
  const [name, setName] = useState('')
  const [selected, setSelected] = useState<readonly TokenScope[]>([])
  const [expiry, setExpiry] = useState(() => defaultExpiry(90))
  const [submitted, setSubmitted] = useState(false)
  const [secret, setSecret] = useState<string | null>(null)
  const nameMissing = name.trim() === ''
  const problem = expiryProblem(expiry)

  const create = () => {
    setSubmitted(true)
    if (nameMissing || selected.length === 0 || problem) return
    void run(async () => {
      const expiresAt = expiryTime(expiry)
      const request: CreateTokenRequest = {
        name: name.trim(),
        scopes: [...selected],
        ...(expiresAt !== null && { expires_at: expiresAt }),
      }
      const created = await api.post<CreatedToken>('/tokens', request)
      setSecret(created.secret)
      onCreated()
    })
  }

  if (secret !== null) {
    return (
      <ResponsiveDialog
        open
        onClose={onClose}
        maxWidth="sm"
        title={t('tokens.createdTitle')}
        actions={
          <Button variant="contained" onClick={onClose}>
            {t('common.done')}
          </Button>
        }
      >
        <Stack spacing={2}>
          <SecretDisplay label={t('tokens.secretLabel')} value={secret} concealed />
          <Alert severity="info" variant="outlined">
            {t('tokens.secretHelp')}
          </Alert>
          <CliInstructions />
        </Stack>
      </ResponsiveDialog>
    )
  }

  return (
    <ResponsiveDialog
      open
      onClose={onClose}
      busy={busy}
      maxWidth="sm"
      title={t('tokens.createTitle')}
      onSubmit={create}
      actions={
        <>
          <Button color="inherit" onClick={onClose} disabled={busy}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" variant="contained" loading={busy}>
            {t('tokens.createToken')}
          </Button>
        </>
      }
    >
      <Stack spacing={3} sx={{ pt: 1 }}>
        <TextField
          autoFocus
          required
          fullWidth
          label={t('tokens.name')}
          value={name}
          onChange={(event) => setName(event.target.value)}
          error={submitted && nameMissing}
          helperText={submitted && nameMissing ? t('tokens.nameMissing') : t('tokens.nameHelp')}
          slotProps={{ htmlInput: { maxLength: 100, autoComplete: 'off' } }}
        />
        <FormControl component="fieldset" error={submitted && selected.length === 0}>
          <FormLabel component="legend" sx={{ '&.Mui-focused:not(.Mui-error)': { color: 'text.secondary' } }}>
            {t('tokens.permissions')}
          </FormLabel>
          <FormHelperText sx={{ mx: 0 }}>
            {submitted && selected.length === 0 ? t('tokens.permissionsMissing') : t('tokens.permissionsHelp')}
          </FormHelperText>
          <FormGroup>
            {SCOPES.map(({ scope, label, description }) => (
              <FormControlLabel
                key={scope}
                sx={{ alignItems: 'flex-start', mt: 1 }}
                control={
                  <Checkbox
                    checked={selected.includes(scope)}
                    onChange={(event) =>
                      setSelected(event.target.checked ? [...selected, scope] : selected.filter((entry) => entry !== scope))
                    }
                    slotProps={{ input: { 'aria-label': t(label) } }}
                  />
                }
                label={
                  <>
                    <Typography variant="body2">{t(label)}</Typography>
                    <Typography variant="caption" sx={{ color: 'text.secondary' }}>
                      {t(description)}
                    </Typography>
                  </>
                }
              />
            ))}
          </FormGroup>
        </FormControl>
        <ExpiryField value={expiry} onChange={setExpiry} problem={submitted ? problem : null} />
        {error && (
          <Alert severity="error" variant="outlined">
            {error}
          </Alert>
        )}
      </Stack>
    </ResponsiveDialog>
  )
}
