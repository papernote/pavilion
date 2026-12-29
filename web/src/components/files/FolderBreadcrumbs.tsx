import Breadcrumbs from '@mui/material/Breadcrumbs'
import Link from '@mui/material/Link'
import Typography from '@mui/material/Typography'
import { Link as RouterLink } from 'react-router'
import { paths } from '@/app/paths'
import { useIsMobile } from '@/hooks/useIsMobile'
import { useT } from '@/i18n'

export interface Crumb {
  id: string
  label: string
}

interface FolderBreadcrumbsProps {
  path: readonly Crumb[]
  rootLabel?: string
  /** Without it the entries link to the folder pages. */
  onOpen?: (id: string | null) => void
}

const linkStyle = { typography: 'body2', maxWidth: 180, minHeight: 32, display: 'inline-flex', alignItems: 'center' } as const
const ellipsis = { overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' } as const

export function FolderBreadcrumbs({ path, rootLabel, onOpen }: FolderBreadcrumbsProps) {
  const t = useT()
  const isMobile = useIsMobile()
  const entries: { id: string | null; label: string }[] = [{ id: null, label: rootLabel ?? t('files.myFiles') }, ...path]
  return (
    <Breadcrumbs
      aria-label={t('files.folderPath')}
      expandText={t('files.showFullPath')}
      maxItems={isMobile ? 3 : 5}
      itemsBeforeCollapse={1}
      itemsAfterCollapse={isMobile ? 1 : 3}
    >
      {entries.map(({ id, label }, index) => {
        if (index === entries.length - 1) {
          return (
            <Typography key={id ?? 'root'} aria-current="page" sx={{ ...linkStyle, color: 'text.primary' }}>
              <span style={ellipsis}>{label}</span>
            </Typography>
          )
        }
        const target = onOpen
          ? { component: 'button' as const, type: 'button' as const, onClick: () => onOpen(id) }
          : { component: RouterLink, to: id === null ? paths.files : `${paths.files}/${id}` }
        return (
          <Link key={id ?? 'root'} {...target} color="textSecondary" sx={linkStyle}>
            <span style={ellipsis}>{label}</span>
          </Link>
        )
      })}
    </Breadcrumbs>
  )
}
