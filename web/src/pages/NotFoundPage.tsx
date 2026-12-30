import SearchIcon from '@mui/icons-material/SearchOff'
import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import { Link } from 'react-router'
import { EmptyState } from '@/components/common/StateMessage'
import { useDocumentTitle } from '@/hooks/useDocumentTitle'
import { useT } from '@/i18n'

export function Component() {
  const t = useT()
  useDocumentTitle(t('app.pageNotFound'))
  return (
    <Box component="main">
      <EmptyState
        icon={SearchIcon}
        title={t('app.pageNotFound')}
        description={t('app.pageNotFoundDescription')}
        action={
          <Button component={Link} to="/" variant="outlined" color="inherit">
            {t('common.goToMyFiles')}
          </Button>
        }
      />
    </Box>
  )
}
