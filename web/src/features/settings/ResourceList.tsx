import Alert from '@mui/material/Alert'
import Button from '@mui/material/Button'
import Typography from '@mui/material/Typography'
import type { ReactNode } from 'react'
import { ListSkeleton } from '@/components/common/Skeletons'
import { useT } from '@/i18n'

interface ResourceListProps<T> {
  items: T[] | undefined
  error: string | null
  onRetry: () => void
  emptyText: string
  children: (item: T) => ReactNode
}

export function ResourceList<T>({ items, error, onRetry, emptyText, children }: ResourceListProps<T>) {
  const t = useT()
  return (
    <>
      {error && (
        <Alert
          severity="error"
          variant="outlined"
          sx={{ mb: 2 }}
          action={
            <Button color="inherit" size="small" onClick={onRetry}>
              {t('common.tryAgain')}
            </Button>
          }
        >
          {error}
        </Alert>
      )}
      {!items && !error && <ListSkeleton rows={1} />}
      {items?.length === 0 && (
        <Typography variant="body2" sx={{ color: 'text.secondary' }}>
          {emptyText}
        </Typography>
      )}
      {items?.map(children)}
    </>
  )
}
