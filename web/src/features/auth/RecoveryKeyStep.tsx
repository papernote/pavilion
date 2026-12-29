import DownloadIcon from '@mui/icons-material/DownloadOutlined'
import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import TextField from '@mui/material/TextField'
import Typography from '@mui/material/Typography'
import { type ReactNode, type SubmitEvent, useEffect, useRef, useState } from 'react'
import { SecretDisplay } from '@/components/common/SecretDisplay'
import { t as translate, useT } from '@/i18n'

function pickTwo(count: number): [number, number] {
  const first = Math.floor(Math.random() * count)
  const second = (first + 1 + Math.floor(Math.random() * (count - 1))) % count
  return first < second ? [first, second] : [second, first]
}

function download(recoveryKey: string) {
  const text = translate('auth.recoveryKeyFile', { host: window.location.host, recoveryKey })
  const url = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
  const link = document.createElement('a')
  link.href = url
  link.download = 'pavilion-recovery-key.txt'
  link.click()
  setTimeout(() => URL.revokeObjectURL(url), 10_000)
}

const sameGroup = (entered: string, group: string | undefined) => entered.trim().toUpperCase() === group

export interface RecoveryKeyStepProps {
  recoveryKey: string
  /** What happens to an older key, where there is one. */
  note?: ReactNode
  confirmLabel: string
  /** Called only after the user typed the requested groups correctly. */
  onConfirmed: () => void
}

export function RecoveryKeyStep({ recoveryKey, note, confirmLabel, onConfirmed }: RecoveryKeyStepProps) {
  const t = useT()
  const groups = recoveryKey.split('-')
  const [checking, setChecking] = useState(false)
  const [asked, setAsked] = useState(() => pickTwo(groups.length))
  const [entered, setEntered] = useState<[string, string]>(['', ''])
  const [wrong, setWrong] = useState(false)
  const introRef = useRef<HTMLParagraphElement>(null)

  useEffect(() => {
    if (!checking) introRef.current?.focus()
  }, [checking])

  const startCheck = () => {
    setAsked(pickTwo(groups.length))
    setEntered(['', ''])
    setWrong(false)
    setChecking(true)
  }

  const check = (event: SubmitEvent) => {
    event.preventDefault()
    event.stopPropagation()
    if (asked.every((group, index) => sameGroup(entered[index] ?? '', groups[group]))) onConfirmed()
    else setWrong(true)
  }

  if (!checking) {
    return (
      <Stack spacing={2}>
        <Typography ref={introRef} tabIndex={-1} variant="body2" sx={{ outline: 'none' }}>
          {t('auth.recoveryKeyIntro')}
        </Typography>
        <SecretDisplay label={t('auth.recoveryKey')} value={recoveryKey} />
        {note && (
          <Alert severity="info" variant="outlined">
            {note}
          </Alert>
        )}
        <Button
          variant="outlined"
          color="inherit"
          startIcon={<DownloadIcon />}
          onClick={() => download(recoveryKey)}
        >
          {t('auth.downloadAsText')}
        </Button>
        <Button variant="contained" onClick={startCheck}>
          {t('auth.savedKey')}
        </Button>
      </Stack>
    )
  }

  return (
    <Stack component="form" noValidate spacing={2} onSubmit={check}>
      <Typography variant="body2">{t('auth.checkKeyIntro')}</Typography>
      <Stack direction="row" spacing={2}>
        {asked.map((group, index) => (
          <TextField
            key={group}
            fullWidth
            autoFocus={index === 0}
            label={t('auth.keyGroup', { number: group + 1, total: groups.length })}
            value={entered[index]}
            error={wrong && !sameGroup(entered[index] ?? '', groups[group])}
            onChange={(event) => {
              setWrong(false)
              setEntered(index === 0 ? [event.target.value, entered[1]] : [entered[0], event.target.value])
            }}
            slotProps={{
              htmlInput: { maxLength: 8, autoComplete: 'off', autoCapitalize: 'characters', spellCheck: false },
            }}
          />
        ))}
      </Stack>
      {wrong && (
        <Alert severity="error" variant="outlined">
          {t('auth.keyMismatch')}
        </Alert>
      )}
      <Button type="submit" variant="contained">
        {confirmLabel}
      </Button>
      <Button color="inherit" onClick={() => setChecking(false)}>
        {t('auth.showKeyAgain')}
      </Button>
    </Stack>
  )
}
