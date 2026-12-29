import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import { useState } from 'react'
import { paths } from '@/app/paths'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { ResponsiveDialog } from '@/components/common/ResponsiveDialog'
import { SecretDisplay } from '@/components/common/SecretDisplay'
import { SectionCard, SettingRow } from '@/components/common/SectionCard'
import { ExpiryField } from '@/components/sharing/ExpiryField'
import { ResourceList } from '@/features/settings/ResourceList'
import { describeExpiry } from '@/features/sharing/describeShare'
import { defaultExpiry, expiryProblem, expiryTime } from '@/features/sharing/expiry'
import { useAction } from '@/hooks/useAction'
import { useResource } from '@/hooks/useResource'
import { useRetained } from '@/hooks/useRetained'
import { useT } from '@/i18n'
import { api } from '@/services/api/client'
import type { CreatedInvite, Invite } from '@/services/api/types'
import { explained } from '@/utils/explained'
import { cleanText } from '@/utils/foreignText'
import { formatDate } from '@/utils/formatDate'

const loadInvites = (signal: AbortSignal) => api.get<{ invites: Invite[] }>('/admin/invites', { signal })

// The fragment keeps the code out of requests and server logs.
const inviteLink = (code: string) => `${window.location.origin}${paths.register}#${encodeURIComponent(code)}`

function CreateInviteDialog({ onClose, onCreated }: { onClose: () => void; onCreated: () => void }) {
  const t = useT()
  const { busy, error, run } = useAction()
  const [expiry, setExpiry] = useState(() => defaultExpiry(7))
  const [submitted, setSubmitted] = useState(false)
  const [code, setCode] = useState<string | null>(null)
  const problem = expiryProblem(expiry)

  const create = () => {
    setSubmitted(true)
    if (problem) return
    void run(async () => {
      const expiresAt = expiryTime(expiry)
      const invite = await api.post<CreatedInvite>('/admin/invites', expiresAt === null ? {} : { expires_at: expiresAt })
      setCode(invite.code)
      onCreated()
    })
  }

  if (code !== null) {
    return (
      <ResponsiveDialog
        open
        onClose={onClose}
        maxWidth="sm"
        title={t('admin.inviteReady')}
        actions={
          <Button variant="contained" onClick={onClose}>
            {t('common.done')}
          </Button>
        }
      >
        <Stack spacing={2}>
          <SecretDisplay label={t('admin.inviteLink')} value={inviteLink(code)} />
          <SecretDisplay label={t('admin.inviteCode')} value={code} />
          <Alert severity="info" variant="outlined">
            {t('admin.inviteSecretHelp')}
          </Alert>
        </Stack>
      </ResponsiveDialog>
    )
  }

  return (
    <ResponsiveDialog
      open
      onClose={onClose}
      busy={busy}
      onSubmit={create}
      title={t('admin.createInviteTitle')}
      description={t('admin.createInviteHelp')}
      actions={
        <>
          <Button color="inherit" onClick={onClose} disabled={busy}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" variant="contained" loading={busy}>
            {t('admin.createInvite')}
          </Button>
        </>
      }
    >
      <Stack spacing={2} sx={{ pt: 1 }}>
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

export function InvitesSection() {
  const t = useT()
  const { data, error, reload } = useResource(loadInvites)
  const [creating, setCreating] = useState(false)
  const [deleting, setDeleting] = useState<Invite | null>(null)
  const usedBy = useRetained(deleting)?.used_by
  return (
    <SectionCard
      title={t('admin.invites')}
      description={t('admin.invitesHelp')}
      actions={
        <Button variant="contained" onClick={() => setCreating(true)}>
          {t('admin.createInvite')}
        </Button>
      }
    >
      <ResourceList items={data?.invites} error={error} onRetry={reload} emptyText={t('admin.noInvites')}>
        {(invite) => {
          const label =
            invite.used_by === null ? t('admin.inviteUnused') : t('admin.inviteUsedBy', { name: cleanText(invite.used_by) })
          const created = t('admin.inviteCreated', {
            date: formatDate(invite.created_at),
            name: cleanText(invite.created_by),
          })
          return (
            <SettingRow
              key={invite.id}
              label={label}
              description={
                invite.used_by === null
                  ? t('admin.inviteCreatedExpiry', { created, expiry: describeExpiry(invite.expires_at) })
                  : created
              }
              control={
                <Button
                  color="error"
                  aria-label={t('admin.deleteInviteItem', { invite: label, created })}
                  onClick={() => setDeleting(invite)}
                >
                  {t('common.delete')}
                </Button>
              }
            />
          )
        }}
      </ResourceList>
      {creating && <CreateInviteDialog onClose={() => setCreating(false)} onCreated={reload} />}
      <ConfirmDialog
        open={deleting !== null}
        title={t('admin.deleteInviteTitle')}
        description={
          usedBy ? t('admin.deleteUsedInviteText', { name: cleanText(usedBy) }) : t('admin.deleteUnusedInviteText')
        }
        confirmLabel={t('admin.deleteInvite')}
        destructive
        onConfirm={async () => {
          if (!deleting) return
          await explained(api.delete(`/admin/invites/${deleting.id}`))
          reload()
        }}
        onClose={() => setDeleting(null)}
      />
    </SectionCard>
  )
}
