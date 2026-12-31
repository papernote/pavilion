import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import TextField from '@mui/material/TextField'
import { type SubmitEvent, useState } from 'react'
import { useNotify } from '@/components/common/notifications'
import { SectionCard } from '@/components/common/SectionCard'
import { ListSkeleton } from '@/components/common/Skeletons'
import { ErrorState } from '@/components/common/StateMessage'
import { useAction } from '@/hooks/useAction'
import { type PlainMessageKey, type Translate, useT } from '@/i18n'
import type { ServerSettings } from '@/services/api/types'
import { SettingSwitch } from './SettingSwitch'
import { parseGigabytes, parseShare, parseWhole, toGigabytes } from './sizes'
import { useServerSettings } from './useServerSettings'

type NumberKey =
  | 'max_link_ttl_days'
  | 'default_quota_bytes'
  | 'max_file_bytes'
  | 'backup_interval_hours'
  | 'backup_keep'
  | 'trash_quota_percent'

interface NumberField {
  key: NumberKey
  label: PlainMessageKey
  help: PlainMessageKey
  format: (value: number) => string
  parse: (text: string) => number | null
  problem: (t: Translate) => string
}

const whole = (max: number) => ({
  format: (value: number) => (value === 0 ? '' : String(value)),
  parse: (text: string) => parseWhole(text, max),
  // Without a thousands separator, because the field does not accept one.
  problem: (t: Translate) => t('admin.wholeNumberInvalid', { max: String(max) }),
})
const gigabytes = {
  format: toGigabytes,
  parse: parseGigabytes,
  problem: (t: Translate) => t('admin.sizeInvalid'),
}

const share = {
  format: (percent: number) => String(percent / 100),
  parse: parseShare,
  problem: (t: Translate) => t('admin.trashWeightInvalid'),
}

const FIELDS: NumberField[] = [
  { key: 'max_link_ttl_days', label: 'admin.linkLifetime', help: 'admin.linkLifetimeHelp', ...whole(3650) },
  { key: 'default_quota_bytes', label: 'admin.defaultQuota', help: 'admin.defaultQuotaHelp', ...gigabytes },
  { key: 'max_file_bytes', label: 'admin.maxFileSize', help: 'admin.maxFileSizeHelp', ...gigabytes },
  { key: 'trash_quota_percent', label: 'admin.trashWeight', help: 'admin.trashWeightHelp', ...share },
  { key: 'backup_interval_hours', label: 'admin.backupInterval', help: 'admin.backupIntervalHelp', ...whole(8760) },
  { key: 'backup_keep', label: 'admin.backupKeep', help: 'admin.backupKeepHelp', ...whole(1000) },
]

interface FormProps {
  settings: ServerSettings
  update: (change: Partial<ServerSettings>) => Promise<void>
}

function LimitsForm({ settings, update }: FormProps) {
  const t = useT()
  const notify = useNotify()
  const { busy, error, run } = useAction()
  const [edited, setEdited] = useState<Partial<Record<NumberKey, string>>>({})
  const textOf = ({ key, format }: NumberField) => edited[key] ?? format(settings[key])
  const invalid = FIELDS.some((field) => field.parse(textOf(field)) === null)
  const changed = FIELDS.filter((field) => textOf(field) !== field.format(settings[field.key]))

  const save = (event: SubmitEvent) => {
    event.preventDefault()
    if (busy || invalid || changed.length === 0) return
    const change = Object.fromEntries(changed.map((field) => [field.key, field.parse(textOf(field))])) as Partial<ServerSettings>
    void run(async () => {
      await update(change)
      setEdited({})
      notify(t('admin.settingsSaved'))
    })
  }

  return (
    <Stack component="form" noValidate onSubmit={save} spacing={2.5}>
      {FIELDS.map((field) => {
        const text = textOf(field)
        const isInvalid = field.parse(text) === null
        return (
          <TextField
            key={field.key}
            fullWidth
            label={t(field.label)}
            value={text}
            onChange={(event) => setEdited({ ...edited, [field.key]: event.target.value })}
            error={isInvalid}
            helperText={isInvalid ? field.problem(t) : t(field.help)}
            slotProps={{ htmlInput: { inputMode: 'decimal', autoComplete: 'off' } }}
          />
        )
      })}
      {error && (
        <Alert severity="error" variant="outlined">
          {error}
        </Alert>
      )}
      <Button
        type="submit"
        variant="contained"
        loading={busy}
        disabled={invalid || changed.length === 0}
        sx={{ alignSelf: 'flex-start' }}
      >
        {t('common.save')}
      </Button>
    </Stack>
  )
}

export function SettingsSection() {
  const t = useT()
  const { settings, error, reload, update } = useServerSettings()
  if (!settings) {
    return error ? (
      <ErrorState title={t('admin.settingsLoadFailed')} description={error} onRetry={reload} />
    ) : (
      <ListSkeleton label={t('admin.settingsLoading')} />
    )
  }
  return (
    <Stack spacing={3}>
      <SectionCard title={t('admin.access')}>
        <SettingSwitch
          label={t('admin.openRegistration')}
          description={t('admin.openRegistrationHelp')}
          checked={settings.registration_open}
          confirmOn={{
            title: t('admin.openRegistrationOnTitle'),
            text: t('admin.openRegistrationOnText'),
            label: t('admin.openRegistrationOn'),
          }}
          confirmOff={{
            title: t('admin.openRegistrationOffTitle'),
            text: t('admin.openRegistrationOffText'),
            label: t('admin.openRegistrationOff'),
          }}
          onChange={(registration_open) => update({ registration_open })}
        />
        <SettingSwitch
          label={t('admin.publicLinks')}
          description={t('admin.publicLinksHelp')}
          checked={settings.public_links_enabled}
          confirmOn={{
            title: t('admin.publicLinksOnTitle'),
            text: t('admin.publicLinksOnText'),
            label: t('admin.publicLinksOn'),
          }}
          confirmOff={{
            title: t('admin.publicLinksOffTitle'),
            text: t('admin.publicLinksOffText'),
            label: t('admin.publicLinksOff'),
          }}
          onChange={(public_links_enabled) => update({ public_links_enabled })}
        />
        <SettingSwitch
          label={t('admin.keptTrash')}
          description={t('admin.keptTrashHelp')}
          checked={settings.trash_never_allowed}
          confirmOn={{
            title: t('admin.keptTrashOnTitle'),
            text: t('admin.keptTrashOnText'),
            label: t('admin.keptTrashOn'),
          }}
          confirmOff={{
            title: t('admin.keptTrashOffTitle'),
            text: t('admin.keptTrashOffText'),
            label: t('admin.keptTrashOff'),
          }}
          onChange={(trash_never_allowed) => update({ trash_never_allowed })}
        />
      </SectionCard>
      <SectionCard title={t('admin.limitsAndBackups')}>
        <LimitsForm settings={settings} update={update} />
      </SectionCard>
    </Stack>
  )
}
