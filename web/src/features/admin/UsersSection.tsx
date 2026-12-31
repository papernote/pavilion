import Chip from '@mui/material/Chip'
import Stack from '@mui/material/Stack'
import { useState } from 'react'
import { useCurrentUser, useSession } from '@/app/session'
import { type Action, ActionMenuButton } from '@/components/common/ActionMenu'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { ForeignText } from '@/components/common/ForeignText'
import { useNotify } from '@/components/common/notifications'
import { SectionCard, SettingRow } from '@/components/common/SectionCard'
import { ResourceList } from '@/features/settings/ResourceList'
import { useResource } from '@/hooks/useResource'
import { useRetained } from '@/hooks/useRetained'
import { type PlainMessageKey, type Translate, useT } from '@/i18n'
import { api } from '@/services/api/client'
import type { AdminUser } from '@/services/api/types'
import { explained } from '@/utils/explained'
import { cleanText } from '@/utils/foreignText'
import { formatBytes } from '@/utils/formatBytes'
import { formatDateTime } from '@/utils/formatDate'
import { DeletionDialog } from './DeletionDialog'
import { QuotaDialog } from './QuotaDialog'
import { ScheduledDeletions } from './ScheduledDeletions'
import { UserUsageDialog } from './UserUsageDialog'

type Change = 'disable' | 'enable' | 'promote' | 'demote'

interface ChangeInfo {
  patch: Partial<AdminUser>
  title: `admin.${Change}Title`
  label: PlainMessageKey
  text: PlainMessageKey
  risky: boolean
}

const CHANGES: Record<Change, ChangeInfo> = {
  disable: {
    patch: { disabled: true },
    title: 'admin.disableTitle',
    label: 'admin.disableAccount',
    text: 'admin.disableText',
    risky: true,
  },
  enable: {
    patch: { disabled: false },
    title: 'admin.enableTitle',
    label: 'admin.enableAccount',
    text: 'admin.enableText',
    risky: false,
  },
  promote: {
    patch: { role: 'admin' },
    title: 'admin.promoteTitle',
    label: 'admin.makeAdministrator',
    text: 'admin.promoteText',
    risky: true,
  },
  demote: {
    patch: { role: 'user' },
    title: 'admin.demoteTitle',
    label: 'admin.removeRights',
    text: 'admin.demoteText',
    risky: true,
  },
}

const loadUsers = (signal: AbortSignal) => api.get<{ users: AdminUser[] }>('/admin/users', { signal })

function describeUser(t: Translate, { used_bytes, quota_bytes, last_login_at }: AdminUser): string {
  const used = formatBytes(used_bytes)
  const storage =
    quota_bytes === 0 ? t('admin.storageUsed', { used }) : t('admin.storageUsedOf', { used, quota: formatBytes(quota_bytes) })
  const signIn =
    last_login_at === null ? t('admin.neverSignedIn') : t('admin.lastSignIn', { time: formatDateTime(last_login_at) })
  return `${storage} ${signIn}`
}

export function UsersSection() {
  const t = useT()
  const me = useCurrentUser()
  const { refresh } = useSession()
  const notify = useNotify()
  const { data, error, reload } = useResource(loadUsers)
  const [changing, setChanging] = useState<{ user: AdminUser; change: Change } | null>(null)
  const [quotaOf, setQuotaOf] = useState<AdminUser | null>(null)
  const [deleting, setDeleting] = useState<AdminUser | null>(null)
  const [usageOf, setUsageOf] = useState<AdminUser | null>(null)
  const shown = useRetained(changing)
  const change = shown && CHANGES[shown.change]

  const afterUpdate = async (user: AdminUser) => {
    notify(t('admin.userUpdated', { name: cleanText(user.username) }))
    if (user.id === me.id) await refresh()
    reload()
  }

  const isEnabledAdmin = ({ role, disabled }: AdminUser) => role === 'admin' && !disabled
  const hasOtherAdmin = (user: AdminUser) => data?.users.some((other) => other.id !== user.id && isEnabledAdmin(other)) ?? false

  const actionsFor = (user: AdminUser): Action[] => {
    const actions: Action[] = [
      { id: 'quota', label: t('admin.changeStorageLimit'), onSelect: () => setQuotaOf(user) },
      { id: 'usage', label: t('admin.showApiUsage'), onSelect: () => setUsageOf(user) },
    ]
    // The server would refuse to demote or disable the last administrator.
    if (isEnabledAdmin(user) && !hasOtherAdmin(user)) return actions
    return [
      ...actions,
      ...(user.role === 'admin'
        ? [{ id: 'demote', label: t('admin.removeAdministratorRights'), onSelect: () => setChanging({ user, change: 'demote' }) }]
        : []),
      // The server refuses both while a deletion is scheduled, and never deletes administrators.
      ...(user.role === 'user' && !user.deletion
        ? [{ id: 'promote', label: t('admin.makeAdministrator'), onSelect: () => setChanging({ user, change: 'promote' }) }]
        : []),
      user.disabled
        ? {
            id: 'enable',
            label: t('admin.enableAccount'),
            dividerBefore: true,
            onSelect: () => setChanging({ user, change: 'enable' }),
          }
        : {
            id: 'disable',
            label: t('admin.disableAccount'),
            dividerBefore: true,
            destructive: true,
            onSelect: () => setChanging({ user, change: 'disable' }),
          },
      ...(user.role === 'user' && !user.deletion
        ? [{ id: 'delete', label: t('admin.deleteAccount'), destructive: true, onSelect: () => setDeleting(user) }]
        : []),
    ]
  }

  return (
    <Stack spacing={3}>
      <ScheduledDeletions users={data?.users ?? []} onCancelled={reload} />
      <SectionCard
        title={t('admin.users')}
        description={t('admin.usersHelp')}
      >
        <ResourceList items={data?.users} error={error} onRetry={reload} emptyText={t('admin.noUsers')}>
          {(user) => (
            <SettingRow
              key={user.id}
              label={<ForeignText>{user.username}</ForeignText>}
              description={describeUser(t, user)}
              control={
                <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                  {user.id === me.id && <Chip size="small" label={t('admin.you')} />}
                  {user.role === 'admin' && <Chip size="small" label={t('settings.roleAdmin')} />}
                  {user.deletion && <Chip size="small" color="error" variant="outlined" label={t('admin.deletionWaiting')} />}
                  {user.disabled && <Chip size="small" color="error" variant="outlined" label={t('admin.disabled')} />}
                  <ActionMenuButton
                    label={t('common.actionsFor', { name: cleanText(user.username) })}
                    title={cleanText(user.username)}
                    actions={actionsFor(user)}
                  />
                </Stack>
              }
            />
          )}
        </ResourceList>
        <ConfirmDialog
          open={changing !== null}
          title={shown && change ? t(change.title, { name: cleanText(shown.user.username) }) : ''}
          description={
            <>
              {change && t(change.text)}
              {shown?.user.id === me.id && change?.risky && <strong> {t('admin.ownAccountWarning')}</strong>}
            </>
          }
          confirmLabel={change ? t(change.label) : ''}
          destructive={change?.risky ?? false}
          onConfirm={async () => {
            if (!changing || !change) return
            await explained(api.patch(`/admin/users/${changing.user.id}`, change.patch), { conflict: t('admin.lastAdmin') })
            await afterUpdate(changing.user)
          }}
          onClose={() => setChanging(null)}
        />
        {quotaOf && (
          <QuotaDialog
            key={quotaOf.id}
            user={quotaOf}
            onClose={() => setQuotaOf(null)}
            onSaved={() => void afterUpdate(quotaOf).catch(() => undefined)}
          />
        )}
        {usageOf && <UserUsageDialog user={usageOf} onClose={() => setUsageOf(null)} />}
        {deleting && (
          <DeletionDialog
            key={deleting.id}
            user={deleting}
            onClose={() => setDeleting(null)}
            onScheduled={() => {
              notify(t('admin.deletionScheduled', { name: cleanText(deleting.username) }))
              reload()
            }}
          />
        )}
      </SectionCard>
    </Stack>
  )
}
