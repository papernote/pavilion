import ArrowIcon from '@mui/icons-material/ArrowUpwardOutlined'
import MoreIcon from '@mui/icons-material/MoreHoriz'
import StarIcon from '@mui/icons-material/StarRounded'
import Box from '@mui/material/Box'
import ButtonBase from '@mui/material/ButtonBase'
import Checkbox from '@mui/material/Checkbox'
import IconButton from '@mui/material/IconButton'
import Typography from '@mui/material/Typography'
import { type KeyboardEvent, memo, type MouseEvent, type PointerEvent, useEffect, useId, useRef } from 'react'
import { fileType } from '@/features/files/fileType'
import type { FileItem } from '@/features/files/item'
import { moveTo, select, selectAll, type Selection, toggle, clear } from '@/features/files/selection'
import type { Sort, SortKey } from '@/features/files/sort'
import { useVisibleRows } from '@/features/files/useVisibleRows'
import { useIsMobile } from '@/hooks/useIsMobile'
import { useStableCallback } from '@/hooks/useStableCallback'
import { type PlainMessageKey, useT } from '@/i18n'
import { motion } from '@/theme/motion'
import { frame, layout, radius } from '@/theme/tokens'
import { formatBytes } from '@/utils/formatBytes'
import { formatDate } from '@/utils/formatDate'
import { FileIcon } from './FileIcon'
import { toolbarHeight } from './sizes'

export type FileView = 'list' | 'grid'
export type MenuAnchor = { element: HTMLElement } | { top: number; left: number }

const LONG_PRESS = 500
const MOVE_TOLERANCE = 10
const GAP = 12
const tile = { minWidth: 132, height: 164 }
const rowHeights = { desktop: 48, mobile: 60 }

// Columns depend on the width of the list, which shrinks when the side panel opens.
const wide = '@container files (min-width: 680px)'
const columns = {
  display: 'grid',
  alignItems: 'center',
  gridTemplateColumns: `${layout.touchTarget}px minmax(0, 1fr) ${layout.touchTarget}px`,
  [wide]: { gridTemplateColumns: `${layout.touchTarget}px minmax(0, 1fr) 130px 130px 90px ${layout.touchTarget}px` },
}
const onlyWide = { display: 'none', [wide]: { display: 'block' } }
const onlyNarrow = { [wide]: { display: 'none' } }

interface FileCollectionProps {
  label: string
  items: readonly FileItem[]
  view: FileView
  selection: Selection
  onSelectionChange: (selection: Selection) => void
  /** A cursor movement that selects one item. */
  onActivate: (item: FileItem) => void
  onOpen: (item: FileItem) => void
  onMenu: (item: FileItem, anchor: MenuAnchor) => void
  onRename: () => void
  onDelete: () => void
  onClear: () => void
  sort: Sort
  onSort: (key: SortKey) => void
  /** Shown below the name, for example the folder of a search result. */
  detailOf?: (item: FileItem) => string
  /** Takes the focus after opening a folder with the keyboard. */
  autoFocus?: boolean
}

const sizeOf = (item: FileItem) => (item.size === null ? '' : formatBytes(item.size))
const dateOf = (item: FileItem) => (item.safe ? '' : formatDate(item.modified))

function Name({ item, detail, lines }: { item: FileItem; detail: string | undefined; lines: 1 | 2 }) {
  const t = useT()
  const facts = item.safe ? fileType(item).label : [sizeOf(item), dateOf(item)].filter(Boolean).join(', ')
  return (
    <Box sx={{ minWidth: 0 }}>
      <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.75, minWidth: 0 }}>
        <Typography
          variant="body2"
          title={item.label}
          sx={{
            fontWeight: 500,
            overflow: 'hidden',
            ...(lines === 1
              ? { textOverflow: 'ellipsis', whiteSpace: 'nowrap' }
              : { display: '-webkit-box', WebkitLineClamp: 2, ['WebkitBoxOrient' as string]: 'vertical', overflowWrap: 'anywhere' }),
            color: item.readable ? 'text.primary' : 'error.main',
          }}
        >
          {item.label}
        </Typography>
        {item.node.starred && <StarIcon titleAccess={t('common.starred')} sx={{ fontSize: 16, flexShrink: 0, color: 'text.secondary' }} />}
      </Box>
      <Typography
        variant="caption"
        noWrap
        component="div"
        sx={{ color: 'text.secondary', ...(lines === 1 && detail === undefined && onlyNarrow) }}
      >
        {detail ?? facts}
      </Typography>
    </Box>
  )
}

interface ControlsProps {
  item: FileItem
  selected: boolean
  onToggle: () => void
}

function SelectBox({ item, selected, onToggle }: ControlsProps) {
  const t = useT()
  return (
    <Box data-control sx={{ display: 'grid', placeItems: 'center', width: layout.touchTarget, height: layout.touchTarget }}>
      <Checkbox
        size="small"
        checked={selected}
        onChange={onToggle}
        slotProps={{ input: { 'aria-label': t('files.selectItem', { name: item.label }), tabIndex: -1 } }}
        sx={{ width: '100%', height: '100%' }}
      />
    </Box>
  )
}

function MenuButton({ item, onMenu }: { item: FileItem; onMenu: FileCollectionProps['onMenu'] }) {
  const t = useT()
  return (
    <IconButton
      data-control
      tabIndex={-1}
      aria-label={t('common.actionsFor', { name: item.label })}
      aria-haspopup="menu"
      onClick={(event) => onMenu(item, { element: event.currentTarget })}
      sx={{ '&:hover': { bgcolor: 'transparent' } }}
    >
      <MoreIcon fontSize="small" />
    </IconButton>
  )
}

const itemStyle = (selected: boolean, active: boolean) => ({
  cursor: 'pointer',
  userSelect: 'none' as const,
  WebkitTouchCallout: 'none',
  bgcolor: selected ? 'action.selected' : 'transparent',
  WebkitTapHighlightColor: 'transparent',
  ...motion.colors,
  // Touch screens keep the hover style after a tap.
  '@media (hover: hover)': { '&:hover': { bgcolor: selected ? 'action.selected' : 'action.hover' } },
  '&:active:not(:has([data-control]:active))': { bgcolor: 'action.selected', transitionDuration: '0s' },
  '[role=grid]:focus-visible &': active ? { outline: '2px solid', outlineColor: 'primary.main', outlineOffset: '-2px' } : {},
})

interface FileEntryProps {
  item: FileItem
  index: number
  id: string
  isList: boolean
  height: number
  selected: boolean
  active: boolean
  detail: string | undefined
  onToggle: (id: string) => void
  onMenu: FileCollectionProps['onMenu']
}

/** Memoized, because taps and scrolling change only a few of the visible items. */
const FileEntry = memo(function FileEntry({ item, index, id, isList, height, selected, active, detail, onToggle, onMenu }: FileEntryProps) {
  const selectBox = item.safe ? <span /> : <SelectBox item={item} selected={selected} onToggle={() => onToggle(item.id)} />
  const menuButton = <MenuButton item={item} onMenu={onMenu} />
  if (isList) {
    return (
      <Box
        id={id}
        role="row"
        aria-selected={selected}
        aria-rowindex={index + 2}
        data-id={item.id}
        sx={{
          ...columns,
          height,
          borderTop: index === 0 ? 0 : 1,
          borderColor: 'divider',
          ...itemStyle(selected, active),
        }}
      >
        <Box role="gridcell">{selectBox}</Box>
        <Box role="gridcell" sx={{ display: 'flex', alignItems: 'center', gap: 1.5, minWidth: 0, pr: 1 }}>
          <FileIcon item={item} size={26} />
          <Name item={item} detail={detail} lines={1} />
        </Box>
        {[dateOf(item), fileType(item).label, sizeOf(item)].map((text, column) => (
          <Typography key={column} role="gridcell" component="div" variant="caption" noWrap sx={{ color: 'text.secondary', pr: 1, ...onlyWide }}>
            {text}
          </Typography>
        ))}
        <Box role="gridcell">{menuButton}</Box>
      </Box>
    )
  }
  return (
    <Box
      id={id}
      role="gridcell"
      aria-selected={selected}
      data-id={item.id}
      sx={{
        height,
        minWidth: 0,
        border: 1,
        borderColor: selected ? 'primary.main' : 'divider',
        display: 'flex',
        flexDirection: 'column',
        borderRadius: `${radius.control}px`,
        ...itemStyle(selected, active),
      }}
    >
      <Box sx={{ display: 'flex', justifyContent: 'space-between' }}>
        {selectBox}
        {menuButton}
      </Box>
      <Box sx={{ display: 'grid', justifyItems: 'center', mt: -1 }}>
        <FileIcon item={item} size={44} />
      </Box>
      <Box sx={{ px: 1.25, mt: 0.75 }}>
        <Name item={item} detail={detail} lines={2} />
      </Box>
    </Box>
  )
})

const headers: { key: SortKey; label: PlainMessageKey }[] = [
  { key: 'name', label: 'files.name' },
  { key: 'modified', label: 'files.columnModified' },
  { key: 'type', label: 'files.columnType' },
  { key: 'size', label: 'files.columnSize' },
]

interface HeaderRowProps extends Pick<FileCollectionProps, 'sort' | 'onSort'> {
  all: boolean
  some: boolean
  onToggleAll: () => void
}

function HeaderRow({ sort, onSort, all, some, onToggleAll }: HeaderRowProps) {
  const t = useT()
  return (
    <Box role="row" aria-rowindex={1} data-control sx={{ ...columns, borderBottom: 1, borderColor: 'divider', height: layout.touchTarget }}>
      <Box role="columnheader">
        <Checkbox
          size="small"
          checked={all}
          indeterminate={some && !all}
          onChange={onToggleAll}
          slotProps={{ input: { 'aria-label': t('files.selectAll') } }}
          sx={{ width: layout.touchTarget, height: layout.touchTarget }}
        />
      </Box>
      {headers.map(({ key, label }) => {
        const sorted = sort.key === key
        return (
          <Box
            key={key}
            role="columnheader"
            aria-sort={sorted ? (sort.direction === 'asc' ? 'ascending' : 'descending') : 'none'}
            sx={key === 'name' ? undefined : onlyWide}
          >
            <ButtonBase
              onClick={() => onSort(key)}
              sx={{ typography: 'caption', color: 'text.secondary', gap: 0.5, minHeight: layout.touchTarget, borderRadius: 1, fontWeight: sorted ? 600 : 400 }}
            >
              {t(label)}
              {sorted && <ArrowIcon sx={{ fontSize: 14, ...motion.turn, transform: sort.direction === 'desc' ? 'rotate(180deg)' : 'none' }} />}
            </ButtonBase>
          </Box>
        )
      })}
      <Box role="columnheader">
        <span className="visually-hidden">{t('files.columnActions')}</span>
      </Box>
    </Box>
  )
}

/** One keyboard, pointer and selection model for the list and the grid; only the cells differ. */
export function FileCollection(props: FileCollectionProps) {
  const { label, items, view, selection, onActivate, onOpen, onMenu, detailOf, autoFocus = false } = props
  const isMobile = useIsMobile()
  const baseId = useId()
  const root = useRef<HTMLDivElement>(null)
  const body = useRef<HTMLDivElement>(null)
  const pointer = useRef({ touch: false, handled: false, x: 0, y: 0, timer: 0 })

  const isList = view === 'list'
  const rowHeight = isList ? (isMobile ? rowHeights.mobile : rowHeights.desktop) : tile.height + GAP
  const { first, last, width, page, scrollToRow } = useVisibleRows(body, rowHeight)
  const perRow = isList ? 1 : Math.max(1, Math.floor((width + GAP) / (tile.minWidth + GAP)))
  const rowCount = Math.ceil(items.length / perRow)
  const order = items.map((item) => item.id)
  const vaults = new Set(items.flatMap((item) => (item.safe ? item.id : [])))
  const selectable = items.length - vaults.size
  // Vaults only take the cursor, because no action works for them together with files.
  const onSelectionChange = (next: Selection) =>
    props.onSelectionChange({ ...next, ids: new Set(Array.from(next.ids).filter((id) => !vaults.has(id))) })
  const byId = (id: string | null) => items.find((item) => item.id === id)
  const optionId = (id: string) => `${baseId}-${id}`
  const activeRow = selection.active === null ? -1 : Math.floor(order.indexOf(selection.active) / perRow)
  const activeShown = activeRow >= first && activeRow <= last

  useEffect(() => {
    if (!autoFocus) return
    // Waits for the shell, which moves the focus to the page after navigation.
    const timer = setTimeout(() => root.current?.focus({ preventScroll: true }))
    return () => clearTimeout(timer)
  }, [autoFocus])

  useEffect(() => () => clearTimeout(pointer.current.timer), [])

  const itemAt = (target: EventTarget) => {
    const element = target as Element
    if (element.closest('[data-control]')) return undefined
    return byId(element.closest<HTMLElement>('[data-id]')?.dataset.id ?? null)
  }

  const addToSelection = (id: string) => {
    if (!selection.ids.has(id)) onSelectionChange(toggle(selection, id))
  }

  const onPointerDown = (event: PointerEvent) => {
    const state = pointer.current
    clearTimeout(state.timer)
    Object.assign(state, { touch: event.pointerType === 'touch', handled: false, x: event.clientX, y: event.clientY })
    const item = itemAt(event.target)
    if (!item || !state.touch) return
    state.timer = window.setTimeout(() => {
      state.handled = true
      addToSelection(item.id)
    }, LONG_PRESS)
  }

  const onPointerMove = (event: PointerEvent) => {
    const { x, y, timer } = pointer.current
    if (Math.hypot(event.clientX - x, event.clientY - y) > MOVE_TOLERANCE) clearTimeout(timer)
  }

  const endPress = () => clearTimeout(pointer.current.timer)

  const onClick = (event: MouseEvent) => {
    if (pointer.current.handled) {
      pointer.current.handled = false
      return
    }
    const item = itemAt(event.target)
    if (!item) {
      if (!(event.target as Element).closest('[data-control]')) props.onClear()
      return
    }
    if (isMobile || pointer.current.touch) {
      if (selection.ids.size > 0) onSelectionChange(toggle(selection, item.id))
      else onOpen(item)
      return
    }
    const modifiers = { toggle: event.ctrlKey || event.metaKey, range: event.shiftKey }
    if (modifiers.toggle || modifiers.range) {
      onSelectionChange(select(selection, order, item.id, modifiers))
      return
    }
    // The second click of a double click could hit an item of the folder that the first one opened.
    if (event.detail > 1) return
    onSelectionChange({ ...selection, anchor: item.id, active: item.id })
    onOpen(item)
  }

  const onContextMenu = (event: MouseEvent) => {
    const fromKeyboard = event.target === root.current
    const item = fromKeyboard ? byId(selection.active) : itemAt(event.target)
    if (!item) return
    event.preventDefault()
    if (pointer.current.touch && !fromKeyboard) {
      clearTimeout(pointer.current.timer)
      pointer.current.handled = true
      addToSelection(item.id)
      return
    }
    if (!selection.ids.has(item.id)) onSelectionChange(select(selection, order, item.id))
    const box = fromKeyboard ? document.getElementById(optionId(item.id))?.getBoundingClientRect() : undefined
    onMenu(item, box ? { top: box.bottom, left: box.left + layout.touchTarget } : { top: event.clientY, left: event.clientX })
  }

  const move = (index: number, event: KeyboardEvent) => {
    const modifiers = { toggle: event.ctrlKey || event.metaKey, range: event.shiftKey }
    const next = moveTo(selection, order, index, modifiers)
    onSelectionChange(next)
    if (next.active !== null) scrollToRow(Math.floor(order.indexOf(next.active) / perRow), toolbarHeight)
    const item = byId(next.active)
    if (item && !modifiers.toggle && !modifiers.range && next.active !== selection.active) onActivate(item)
  }

  const onKeyDown = (event: KeyboardEvent) => {
    if (event.target !== root.current) return
    const current = selection.active === null ? -1 : order.indexOf(selection.active)
    const start = current < 0
    const command = event.ctrlKey || event.metaKey
    const moves: Record<string, number | undefined> = {
      ArrowDown: start ? 0 : Math.min(current + perRow, items.length - 1),
      ArrowUp: start ? 0 : current - perRow < 0 ? current : current - perRow,
      ArrowRight: isList ? undefined : current + 1,
      ArrowLeft: isList ? undefined : Math.max(0, current - 1),
      Home: 0,
      End: items.length - 1,
      PageDown: Math.max(0, current) + page * perRow,
      PageUp: Math.max(0, current) - page * perRow,
    }
    const target = moves[event.key]
    const active = byId(selection.active)
    if (target !== undefined) move(target, event)
    else if (command && event.key.toLowerCase() === 'a') onSelectionChange(selectAll(selection, order))
    else if (event.key === ' ' && active) onSelectionChange(toggle(selection, active.id))
    else if (event.key === 'Enter' && active) onOpen(active)
    else if (event.key === 'F2') props.onRename()
    else if (event.key === 'Delete') props.onDelete()
    else if (event.key === 'Escape') props.onClear()
    else return
    event.preventDefault()
  }

  const toggleItem = useStableCallback((id: string) => onSelectionChange(toggle(selection, id)))
  const openMenu = useStableCallback(onMenu)

  const renderEntries = (start: number, end: number) =>
    items.slice(start, end).map((item, offset) => (
      <FileEntry
        key={item.id}
        item={item}
        index={start + offset}
        id={optionId(item.id)}
        isList={isList}
        height={isList ? rowHeight : tile.height}
        selected={selection.ids.has(item.id)}
        active={selection.active === item.id}
        detail={detailOf?.(item)}
        onToggle={toggleItem}
        onMenu={openMenu}
      />
    ))

  const from = Math.min(first, rowCount)
  const to = Math.min(last + 1, rowCount)
  return (
    <Box
      ref={root}
      role="grid"
      tabIndex={0}
      aria-label={label}
      aria-multiselectable
      aria-rowcount={isList ? rowCount + 1 : rowCount}
      aria-activedescendant={selection.active !== null && activeShown ? optionId(selection.active) : undefined}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={endPress}
      onPointerCancel={endPress}
      onClick={onClick}
      onContextMenu={onContextMenu}
      onKeyDown={onKeyDown}
      sx={{ containerType: 'inline-size', containerName: 'files', outline: 'none', ...(isList && frame) }}
    >
      {isList && (
        <HeaderRow
          sort={props.sort}
          onSort={props.onSort}
          all={selectable > 0 && selection.ids.size === selectable}
          some={selection.ids.size > 0}
          onToggleAll={() => onSelectionChange(selection.ids.size === selectable ? clear(selection) : selectAll(selection, order))}
        />
      )}
      <Box ref={body} role="rowgroup" sx={{ position: 'relative' }} style={{ height: rowCount * rowHeight }}>
        <Box key={view} role="presentation" sx={{ position: 'absolute', left: 0, right: 0 }} style={{ top: from * rowHeight }}>
          {isList
            ? renderEntries(from, to)
            : Array.from({ length: Math.max(0, to - from) }, (_, index) => (
                <Box
                  key={from + index}
                  role="row"
                  aria-rowindex={from + index + 1}
                  sx={{ display: 'grid', gap: `${GAP}px`, pb: `${GAP}px`, justifyContent: 'start' }}
                  style={{ gridTemplateColumns: `repeat(${perRow}, ${tile.minWidth}px)` }}
                >
                  {renderEntries((from + index) * perRow, (from + index + 1) * perRow)}
                </Box>
              ))}
        </Box>
      </Box>
    </Box>
  )
}
