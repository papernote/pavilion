import { type PlainMessageKey, t } from '@/i18n'

const LABELS: Record<string, PlainMessageKey> = {
  register: 'settings.eventRegister',
  login: 'settings.eventLogin',
  login_failed: 'settings.eventLoginFailed',
  logout: 'settings.eventLogout',
  passkey_added: 'settings.eventPasskeyAdded',
  passkey_removed: 'settings.eventPasskeyRemoved',
  passkey_login: 'settings.eventPasskeyLogin',
  passkey_failed: 'settings.eventPasskeyFailed',
  passkey_clone_suspected: 'settings.eventPasskeyCloneSuspected',
  password_changed: 'settings.eventPasswordChanged',
  recovery_key_changed: 'settings.eventRecoveryKeyChanged',
  recovery_started: 'settings.eventRecoveryStarted',
  recovery_failed: 'settings.eventRecoveryFailed',
  account_recovered: 'settings.eventAccountRecovered',
  credential_check_failed: 'settings.eventCredentialCheckFailed',
  device_registered: 'settings.eventDeviceRegistered',
  device_removed: 'settings.eventDeviceRemoved',
  totp_enabled: 'settings.eventTotpEnabled',
  totp_disabled: 'settings.eventTotpDisabled',
  totp_failed: 'settings.eventTotpFailed',
  session_revoked: 'settings.eventSessionRevoked',
  vault_rotated: 'settings.eventVaultRotated',
  safe_created: 'settings.eventSafeCreated',
  safe_deleted: 'settings.eventSafeDeleted',
  share_created: 'settings.eventShareCreated',
  share_revoked: 'settings.eventShareRevoked',
  share_removed: 'settings.eventShareRemoved',
  share_updates_stopped: 'settings.eventShareUpdatesStopped',
  trash_days_changed: 'settings.eventTrashDaysChanged',
  token_created: 'settings.eventTokenCreated',
  token_deleted: 'settings.eventTokenDeleted',
  invite_created: 'settings.eventInviteCreated',
  invite_deleted: 'settings.eventInviteDeleted',
  account_deletion_scheduled: 'settings.eventAccountDeletionScheduled',
  account_deletion_cancelled: 'settings.eventAccountDeletionCancelled',
  account_deletion_postponed: 'settings.eventAccountDeletionPostponed',
  account_deleted: 'settings.eventAccountDeleted',
  user_updated: 'settings.eventUserUpdated',
  settings_changed: 'settings.eventSettingsChanged',
  backup_created: 'settings.eventBackupCreated',
}

/** Unknown types from newer servers are shown as plain words. */
export function describeEvent(type: string): string {
  const label = Object.hasOwn(LABELS, type) ? LABELS[type] : undefined
  if (label) return t(label)
  const words = type.replaceAll('_', ' ')
  return words.charAt(0).toUpperCase() + words.slice(1)
}
