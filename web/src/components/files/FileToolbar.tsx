import ClearIcon from '@mui/icons-material/CloseOutlined'
import GridIcon from '@mui/icons-material/GridViewOutlined'
import SortIcon from '@mui/icons-material/SortOutlined'
import ListIcon from '@mui/icons-material/ViewListOutlined'
import Box from '@mui/material/Box'
import IconButton from '@mui/material/IconButton'
import Tooltip from '@mui/material/Tooltip'
import Typography from '@mui/material/Typography'
import { type Action, ActionMenuButton } from '@/components/common/ActionMenu'
import type { Sort, SortKey } from '@/features/files/sort'
import { useIsMobile } from '@/hooks/useIsMobile'
import { type PlainMessageKey, useT } from '@/i18n'
import { motion } from '@/theme/motion'
import type { FileView } from './FileCollection'
import { toolbarHeight } from './sizes'

interface FileToolbarProps {
  total: number
  selected: number
  actions: Action[]
  onClear: () => void
  view: FileView
  onViewChange: (view: FileView) => void
  sort: Sort
  onSort: (key: SortKey) => void
}

const sortLabels: Partial<Record<SortKey, PlainMessageKey>> = {
  name: 'files.columnName',
  modified: 'files.columnModified',
  type: 'files.columnType',
  size: 'files.columnSize',
}

const menuIds = ['trash']
const bulkMenuIds = [...menuIds, 'move', 'copy']

interface SelectionActionsProps {
  actions: Action[]
  visible: number
  /** Actions that never become buttons. */
  inMenu: readonly string[]
}

function SelectionActions({ actions, visible, inMenu }: SelectionActionsProps) {
  const t = useT()
  const buttons = actions.filter((action) => !inMenu.includes(action.id)).slice(0, visible)
  const rest = actions.filter((action) => !buttons.includes(action))
  return (
    <>
      {buttons.map((action) => (
        <Tooltip key={action.id} title={action.label}>
          <IconButton aria-label={action.label} onClick={action.onSelect} sx={action.destructive ? { color: 'error.main' } : undefined}>
            {action.icon}
          </IconButton>
        </Tooltip>
      ))}
      {rest.length > 0 && <ActionMenuButton label={t('files.moreActions')} actions={rest} />}
    </>
  )
}

/** Stays visible while the list scrolls and keeps its height, so nothing jumps when a selection starts. */
export function FileToolbar({ total, selected, actions, onClear, view, onViewChange, sort, onSort }: FileToolbarProps) {
  const t = useT()
  const isMobile = useIsMobile()
  const isGrid = view === 'grid'
  const viewLabel = isGrid ? t('files.showAsList') : t('files.showAsGrid')
  const sortedLabel = sort.direction === 'asc' ? 'files.sortedAscending' : 'files.sortedDescending'
  const sortActions = Object.entries(sortLabels).map(([key, label]) => ({
    id: key,
    label: sort.key === key ? t(sortedLabel, { column: t(label) }) : t(label),
    selected: sort.key === key,
    onSelect: () => onSort(key as SortKey),
  }))
  return (
    <Box
      sx={{
        position: 'sticky',
        top: 0,
        zIndex: 2,
        height: toolbarHeight,
        display: 'flex',
        alignItems: 'center',
        bgcolor: 'background.default',
      }}
    >
      {selected > 0 ? (
        <Box role="toolbar" aria-label={t('files.selection')} sx={{ display: 'flex', alignItems: 'center', flex: 1, minWidth: 0, ...motion.fade }}>
          <IconButton aria-label={t('files.clearSelection')} onClick={onClear}>
            <ClearIcon />
          </IconButton>
          <Typography variant="body2" noWrap role="status" sx={{ fontWeight: 550, flex: 1, minWidth: 0, ml: 0.5 }}>
            {t('files.selected', { count: selected })}
          </Typography>
          <SelectionActions actions={actions} visible={isMobile ? 2 : 6} inMenu={selected > 1 ? bulkMenuIds : menuIds} />
        </Box>
      ) : (
        <>
          <Typography variant="caption" sx={{ color: 'text.secondary', flex: 1 }}>
            {t('common.items', { count: total })}
          </Typography>
          <ActionMenuButton label={t('files.sort')} title={t('files.sortBy')} icon={<SortIcon />} actions={sortActions} />
          <Tooltip title={viewLabel}>
            <IconButton aria-label={viewLabel} onClick={() => onViewChange(isGrid ? 'list' : 'grid')}>
              {isGrid ? <ListIcon /> : <GridIcon />}
            </IconButton>
          </Tooltip>
        </>
      )}
    </Box>
  )
}
