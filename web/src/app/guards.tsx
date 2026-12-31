import { Navigate, Outlet, useLocation } from 'react-router'
import { PageSkeleton } from '@/components/common/Skeletons'
import { ErrorState } from '@/components/common/StateMessage'
import { AppShell } from '@/components/layout/AppShell'
import { DeletionNotice } from '@/components/layout/DeletionNotice'
import { LockedPage } from '@/features/auth/LockedPage'
import { useT } from '@/i18n'
import { useUpdateState } from '@/services/pwa/updates'
import { paths } from './paths'
import { useCurrentUser, useSession } from './session'

export function RoutePending() {
  return <PageSkeleton />
}

function ServerUnreachable({ message, offline }: { message: string; offline: boolean }) {
  const t = useT()
  const { refresh } = useSession()
  return (
    <ErrorState
      title={t(offline ? 'app.noConnection' : 'app.notStarted')}
      description={offline ? t('app.filesNotOffline') : message}
      onRetry={() => void refresh().catch(() => undefined)}
    />
  )
}

function SignOutFailed() {
  const t = useT()
  const { signOut } = useSession()
  return (
    <ErrorState
      title={t('app.notSignedOut')}
      description={t('app.notSignedOutDescription')}
      onRetry={() => void signOut()}
    />
  )
}

export function RequireSession() {
  const { state } = useSession()
  const location = useLocation()
  switch (state.status) {
    case 'loading':
      return <RoutePending />
    case 'error':
      return <ServerUnreachable message={state.message} offline={state.offline} />
    case 'unauthenticated':
      // After an explicit sign-out, someone else may be the next to sign in.
      return <Navigate to={paths.login} replace state={state.signOut ? null : { from: location.pathname }} />
    case 'locked':
      return <LockedPage key={state.user.id} state={state} />
    case 'authenticated':
      return (
        // No dialog or typed password may survive a change of the account.
        <AppShell key={state.user.id}>
          <DeletionNotice />
          <Outlet />
        </AppShell>
      )
  }
}

export function RequireAdmin() {
  const { role } = useCurrentUser()
  return role === 'admin' ? <Outlet /> : <Navigate to={paths.files} replace />
}

export function RedirectIfSignedIn() {
  const { state } = useSession()
  const { pathname, state: origin } = useLocation() as { pathname: string; state: { from?: string } | null }
  if (state.status === 'loading') return <RoutePending />
  if (state.status === 'error') return <ServerUnreachable message={state.message} offline={state.offline} />
  if (state.status === 'unauthenticated') {
    if (state.signOut === 'pending') return <RoutePending />
    if (state.signOut === 'failed') return <SignOutFailed />
    const isSetup = pathname === paths.setup
    const initialized = state.server?.initialized
    if (initialized === false && !isSetup) return <Navigate to={paths.setup} replace state={origin} />
    if (initialized === true && isSetup) return <Navigate to={paths.login} replace state={origin} />
    return <Outlet />
  }
  return <Navigate to={origin?.from ?? paths.files} replace />
}

export function RouteError() {
  const t = useT()
  const { available, held } = useUpdateState()
  const { pathname } = useLocation()
  const advice = (pathname.startsWith('/s/') || pathname === paths.register)
    ? t('app.openLinkAgain')
    : held
      ? t('app.waitThenReload')
      : t('app.reloadToContinue')
  return (
    <ErrorState
      title={t(available ? 'app.updated' : 'app.pageNotOpened')}
      description={available ? advice : t('app.pageNotOpenedReason', { advice })}
      {...(!held && { retryLabel: t('app.reload'), onRetry: () => window.location.reload() })}
    />
  )
}
