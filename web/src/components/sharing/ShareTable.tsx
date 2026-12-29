import Box from '@mui/material/Box'
import Link from '@mui/material/Link'
import Typography from '@mui/material/Typography'
import type { ReactNode } from 'react'
import { ForeignText } from '@/components/common/ForeignText'
import { describeExpiryDay } from '@/features/sharing/describeShare'
import { expiresSoon, hasExpired } from '@/features/sharing/expiry'
import { useT } from '@/i18n'
import type { Timestamp } from '@/services/api/types'
import { motion } from '@/theme/motion'
import { frame, layout } from '@/theme/tokens'
import { formatDate, formatDateTime } from '@/utils/formatDate'

const wide = '@container shares (min-width: 900px)'
const onlyWide = { display: 'none', [wide]: { display: 'block' } }
const onlyNarrow = { [wide]: { display: 'none' } }
const columns = {
  display: 'grid',
  alignItems: 'center',
  columnGap: 1.5,
  pl: 2,
  pr: 0.5,
  gridTemplateColumns: 'minmax(0, 1fr) auto',
  [wide]: { gridTemplateColumns: 'minmax(0, 1fr) 160px 80px 120px 170px 80px' },
}

export interface ShareTableProps {
  label: string
  /** Heads the column with the people. */
  personLabel: string
  /** Shown below the table where it has no column headers. */
  narrowNote?: string
  children: ReactNode
}

/** Looks like the list of files, with a column for the person on the other side. */
export function ShareTable({ label, personLabel, narrowNote, children }: ShareTableProps) {
  const t = useT()
  return (
    // Leaves room for the floating transfer panel below the last row.
    <Box sx={{ pb: 10, containerType: 'inline-size', containerName: 'shares', ...motion.fade }}>
      <Box role="table" aria-label={label} sx={frame}>
        <Box role="row" sx={{ ...columns, display: 'none', height: layout.touchTarget, [wide]: { ...columns[wide], display: 'grid' } }}>
          {[t('files.columnName'), personLabel, t('files.columnSize'), t('sharing.shared'), t('sharing.expiryLabel')].map((text) => (
            <Typography key={text} role="columnheader" component="div" variant="caption" noWrap sx={{ color: 'text.secondary' }}>
              {text}
            </Typography>
          ))}
          <Box role="columnheader">
            <span className="visually-hidden">{t('files.columnActions')}</span>
          </Box>
        </Box>
        {children}
      </Box>
      {narrowNote && (
        <Typography variant="caption" component="p" sx={{ color: 'text.secondary', mt: 1, px: 2, ...onlyNarrow }}>
          {narrowNote}
        </Typography>
      )}
    </Box>
  )
}

export interface ShareTableRowProps {
  icon: ReactNode
  name: string
  /** Makes the whole row open the share. */
  onOpen?: () => void
  person: { avatar: ReactNode; name: ReactNode }
  /** The size of a file, or the number of items. */
  amount: string
  sharedAt: Timestamp
  expiresAt: Timestamp | null
  /** The one fact next to the person in a narrow table; an expiry that is near always wins. */
  summary: 'amount' | 'expiry'
  /** Why the share could not be opened. */
  problem?: string | undefined
  actions: ReactNode
}

export function ShareTableRow({ icon, name, onOpen, person, amount, sharedAt, expiresAt, summary, problem, actions }: ShareTableRowProps) {
  const t = useT()
  const isExpired = hasExpired(expiresAt)
  const isSoon = expiresSoon(expiresAt)
  const isUrgent = isExpired || isSoon
  const expiryColor = isExpired ? 'error.main' : isSoon ? 'text.primary' : 'text.secondary'
  const expiryText = () => {
    if (expiresAt === null) return t('sharing.expiryNever')
    if (isExpired) return describeExpiryDay(expiresAt)
    return isSoon ? formatDateTime(expiresAt) : formatDate(expiresAt)
  }
  return (
    <Box
      role="row"
      sx={{
        ...columns,
        position: 'relative',
        minHeight: 60,
        py: 0.5,
        borderTop: 1,
        borderColor: 'divider',
        ...motion.colors,
        ...(onOpen && { '&:hover': { bgcolor: 'action.hover' } }),
        // The first row has no header above it while the table is narrow.
        '&:nth-of-type(2)': { borderTopWidth: 0, [wide]: { borderTopWidth: 1 } },
        [wide]: { ...columns[wide], minHeight: 48 },
      }}
    >
      <Box role="cell" sx={{ display: 'flex', alignItems: 'center', gap: 1.5, minWidth: 0 }}>
        {icon}
        <Box sx={{ minWidth: 0, overflowWrap: 'anywhere' }}>
          <Typography variant="body2" component="div" noWrap title={name} sx={{ fontWeight: 500 }}>
            {onOpen ? (
              <Link
                component="button"
                type="button"
                color="inherit"
                underline="none"
                noWrap
                onClick={onOpen}
                // The invisible layer covers the row, so that a click anywhere opens it.
                sx={{ font: 'inherit', display: 'block', maxWidth: '100%', textAlign: 'left', '&::after': { content: '""', position: 'absolute', inset: 0 } }}
              >
                <ForeignText maxLength={255}>{name}</ForeignText>
              </Link>
            ) : (
              <ForeignText maxLength={255}>{name}</ForeignText>
            )}
          </Typography>
          {problem && (
            <Typography variant="caption" component="div" sx={{ color: 'text.secondary' }}>
              {problem}
            </Typography>
          )}
          <Typography
            variant="caption"
            component="div"
            sx={{ display: 'flex', columnGap: 1.5, whiteSpace: 'nowrap', color: 'text.secondary', ...onlyNarrow }}
          >
            <Box component="span" sx={{ minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis' }}>
              {person.name}
            </Box>
            {!problem && (
              <Box component="span" sx={{ flexShrink: 0, ...(isUrgent && { color: expiryColor }) }}>
                {isUrgent || summary === 'expiry' ? describeExpiryDay(expiresAt) : amount}
              </Box>
            )}
          </Typography>
        </Box>
      </Box>
      <Box role="cell" sx={{ display: 'none', alignItems: 'center', gap: 1, minWidth: 0, [wide]: { display: 'flex' } }}>
        {person.avatar}
        <Typography variant="caption" component="div" noWrap>
          {person.name}
        </Typography>
      </Box>
      <Typography role="cell" component="div" variant="caption" noWrap sx={{ color: 'text.secondary', ...onlyWide }}>
        {amount}
      </Typography>
      <Typography role="cell" component="div" variant="caption" noWrap sx={{ color: 'text.secondary', ...onlyWide }}>
        {formatDate(sharedAt)}
      </Typography>
      <Typography role="cell" component="div" variant="caption" noWrap sx={{ color: expiryColor, ...onlyWide }}>
        {expiryText()}
      </Typography>
      <Box role="cell" sx={{ position: 'relative', zIndex: 1, display: 'flex', justifyContent: 'flex-end' }}>
        {actions}
      </Box>
    </Box>
  )
}
