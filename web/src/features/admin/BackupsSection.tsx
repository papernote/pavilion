import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import { useState } from 'react'
import { type Column, DataTable } from '@/components/admin/DataTable'
import { ForeignText } from '@/components/common/ForeignText'
import { useNotify } from '@/components/common/notifications'
import { SectionCard } from '@/components/common/SectionCard'
import { ListSkeleton } from '@/components/common/Skeletons'
import { ErrorState } from '@/components/common/StateMessage'
import { useAction } from '@/hooks/useAction'
import { useResource } from '@/hooks/useResource'
import { useT } from '@/i18n'
import { api } from '@/services/api/client'
import type { Backup } from '@/services/api/types'
import { formatBytes } from '@/utils/formatBytes'
import { formatDateTime } from '@/utils/formatDate'

interface BackupsResponse {
  backups: Backup[]
}

const loadBackups = (signal: AbortSignal) => api.get<BackupsResponse>('/admin/backups', { signal })

const columns: Column<Backup>[] = [
  { id: 'created', label: 'admin.columnCreated', render: ({ created_at }) => formatDateTime(created_at) },
  { id: 'size', label: 'admin.columnSize', align: 'right', render: ({ size }) => formatBytes(size) },
  { id: 'name', label: 'admin.columnFile', render: ({ name }) => <ForeignText maxLength={255}>{name}</ForeignText> },
]

export function BackupsSection() {
  const t = useT()
  const notify = useNotify()
  const { data, error, reload } = useResource(loadBackups)
  const [created, setCreated] = useState<BackupsResponse | null>(null)
  const action = useAction()
  const backups = (created ?? data)?.backups

  const create = () =>
    void action.run(async () => {
      setCreated(await api.post<BackupsResponse>('/admin/backups', {}))
      notify(t('admin.backupCreated'))
    })

  return (
    <Stack spacing={3}>
      <Alert severity="warning" variant="outlined">
        {t('admin.backupsWarning')}
      </Alert>
      <SectionCard
        title={t('admin.databaseBackups')}
        description={t('admin.backupsHelp')}
        actions={
          <Button variant="contained" onClick={create} loading={action.busy}>
            {t('admin.backUpNow')}
          </Button>
        }
      >
        {action.error && (
          <Alert severity="error" variant="outlined" sx={{ mb: 2 }}>
            {action.error}
          </Alert>
        )}
        {error && !backups && <ErrorState title={t('admin.backupsLoadFailed')} description={error} onRetry={reload} />}
        {!backups && !error && <ListSkeleton rows={1} />}
        {backups?.length === 0 && (
          <Typography variant="body2" sx={{ color: 'text.secondary' }}>
            {t('admin.noBackups')}
          </Typography>
        )}
        {backups && backups.length > 0 && (
          <DataTable label={t('admin.databaseBackups')} columns={columns} rows={backups} rowKey={({ name }) => name} />
        )}
      </SectionCard>
    </Stack>
  )
}
