import Button from '@mui/material/Button'
import { useT } from '@/i18n'
import { useConfirmedSignOut } from './useConfirmedSignOut'

export function SignOutButton() {
  const t = useT()
  const { requestSignOut, dialog } = useConfirmedSignOut()
  return (
    <>
      <Button color="inherit" onClick={requestSignOut}>
        {t('common.signOut')}
      </Button>
      {dialog}
    </>
  )
}
