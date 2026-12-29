import { useSession } from '@/app/session'
import { useInvite } from '@/features/auth/inviteFragment'
import { RegistrationFlow } from '@/features/auth/RegistrationFlow'

export function Component() {
  const { state } = useSession()
  const invite = useInvite()
  const open = state.status === 'unauthenticated' && state.server?.registration_open === true
  return <RegistrationFlow key={invite} mode="register" invite={invite} inviteRequired={!open} />
}
