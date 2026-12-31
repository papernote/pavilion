import SearchIcon from '@mui/icons-material/SearchOffOutlined'
import Box from '@mui/material/Box'
import { type ReactNode, useDeferredValue, useEffect, useMemo, useState } from 'react'
import { useLocation, useNavigate } from 'react-router'
import { paths } from '@/app/paths'
import { useCurrentUser } from '@/app/session'
import { ActionMenu } from '@/components/common/ActionMenu'
import { SearchField } from '@/components/common/SearchField'
import { GridSkeleton, ListSkeleton } from '@/components/common/Skeletons'
import { EmptyState, ErrorState } from '@/components/common/StateMessage'
import { TopBarContent } from '@/components/layout/TopBar'
import { DetailsPanel } from '@/components/preview/DetailsPanel'
import { FileViewer } from '@/components/preview/FileViewer'
import { SafeListError } from '@/components/safes/SafeListError'
import { describeError } from '@/features/files/errors'
import { sumFolderSizes, useFolderSizes } from '@/features/files/folderSizes'
import { type FileItem, updateItem } from '@/features/files/item'
import { nodeStore, type NodeQuery } from '@/features/files/nodeStore'
import { clear, emptySelection, prune, selectOnly } from '@/features/files/selection'
import { searchItems, type Sort, sortItems, type SortKey } from '@/features/files/sort'
import { describeTimeLeft } from '@/features/files/trash'
import { type FileActions, useFileActions } from '@/features/files/useFileActions'
import { useNodes } from '@/features/files/useNodes'
import { useStoredSort } from '@/features/files/useStoredSort'
import { safeSessions, type SafeSummary } from '@/features/safes/safeSession'
import { useSafeItems } from '@/features/safes/useSafeItems'
import { useVaultActions } from '@/features/safes/useVaultActions'
import { useIsMobile } from '@/hooks/useIsMobile'
import { useStoredFlag } from '@/hooks/useStoredFlag'
import { useT } from '@/i18n'
import { FileCollection, type MenuAnchor } from './FileCollection'
import { FileToolbar } from './FileToolbar'

const REFRESH_AFTER = 30_000

interface FileBrowserProps {
  label: string
  query: NodeQuery
  /** Receives the actions, so that page buttons share the same dialogs. */
  header: (actions: FileActions) => ReactNode
  empty: (actions: FileActions) => ReactNode
  /** The order of time based pages; others remember what the user chose. */
  fixedSort?: Sort
  isTrash?: boolean
  searchLabel?: string
}

interface OpenMenu {
  items: readonly FileItem[]
  anchor: MenuAnchor
}

const toSummary = (item: FileItem): SafeSummary => ({ id: item.id, name: item.readable ? item.meta.name : null })

function locationNames(all: readonly FileItem[], rootName: string): (item: FileItem) => string {
  const byId = new Map(all.map((item) => [item.id, item]))
  return (item) => {
    const names: string[] = []
    const seen = new Set<string>()
    for (let id = item.parentId; id !== null && !seen.has(id); ) {
      seen.add(id)
      const folder = byId.get(id)
      if (!folder) break
      names.unshift(folder.label)
      id = folder.parentId
    }
    return [rootName, ...names].join(' / ')
  }
}

/** Changes made on other devices appear when the user comes back to the page. */
function useRefreshOnReturn() {
  useEffect(() => {
    let last = Date.now()
    const refresh = () => {
      if (document.visibilityState !== 'visible' || Date.now() - last < REFRESH_AFTER) return
      last = Date.now()
      online()
    }
    const online = () => {
      nodeStore.invalidate()
      void safeSessions.reload()
    }
    document.addEventListener('visibilitychange', refresh)
    window.addEventListener('focus', refresh)
    window.addEventListener('online', online)
    return () => {
      document.removeEventListener('visibilitychange', refresh)
      window.removeEventListener('focus', refresh)
      window.removeEventListener('online', online)
    }
  }, [])
}

/** Use the folder as its key so state never leaks between folders. */
export function FileBrowser({
  label,
  query,
  header,
  empty,
  fixedSort,
  isTrash = false,
  searchLabel,
}: FileBrowserProps) {
  const t = useT()
  const navigate = useNavigate()
  const location = useLocation()
  const isMobile = useIsMobile()
  const [isGrid, setIsGrid] = useStoredFlag('pavilion-files-grid')
  const [storedSort, setStoredSort] = useStoredSort()
  const [chosenSort, setChosenSort] = useState<Sort | null>(null)
  const [search, setSearch] = useState('')
  const [rawSelection, setSelection] = useState(emptySelection)
  const [panelId, setPanelId] = useState<string | null>(null)
  const [viewerId, setViewerId] = useState<string | null>(null)
  const [menu, setMenu] = useState<OpenMenu | null>(null)
  useRefreshOnReturn()

  const searchText = useDeferredValue(search.trim())
  const isSearch = searchText !== ''
  const searchesAll = isSearch && !isTrash
  const { state, reload } = useNodes(searchesAll ? { type: 'view', view: 'all' } : query)
  const listed = state?.items
  const sort = chosenSort ?? fixedSort ?? storedSort

  const fetchedSizes = useFolderSizes(searchesAll ? null : query)
  const sized = useMemo(() => {
    const sizes = searchesAll ? sumFolderSizes(listed ?? []) : fetchedSizes
    return (listed ?? []).map((item) => (item.kind === 'folder' ? updateItem(item, { size: sizes.get(item.id) ?? null }) : item))
  }, [listed, searchesAll, fetchedSizes])

  const vaults = useSafeItems()
  const showsVaults = searchesAll || (query.type === 'folder' && query.parentId === null)
  const items = useMemo(() => {
    const all = showsVaults ? [...sized, ...vaults.items] : sized
    return sortItems(isSearch ? searchItems(all, searchText) : all, sort)
    // The order by type depends on the language.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [sized, showsVaults, vaults.items, isSearch, searchText, sort, t])
  const selection = useMemo(() => prune(rawSelection, items.map((item) => item.id)), [rawSelection, items])
  const selected = useMemo(() => items.filter((item) => selection.ids.has(item.id)), [items, selection])
  const { trash_days: trashDays } = useCurrentUser()
  const timeLeft = (item: FileItem) => describeTimeLeft(item.node.trashed_at, trashDays) ?? ''
  const locationOf = useMemo(() => (searchesAll ? locationNames(listed ?? [], t('common.myFiles')) : undefined), [searchesAll, listed, t])

  const find = (id: string | null) => (id === null ? null : (items.find((item) => item.id === id) ?? null))
  const panelItem = find(panelId)
  const viewerItem = find(viewerId)

  const changeSort = (key: SortKey) => {
    const direction = sort.key === key && sort.direction === 'asc' ? 'desc' : 'asc'
    if (fixedSort) setChosenSort({ key, direction })
    else setStoredSort({ key, direction })
  }

  const vaultActions = useVaultActions()
  const open = (item: FileItem) => {
    if (item.safe) vaultActions.open(toSummary(item))
    else if (item.kind === 'folder' && !isTrash) void navigate(`${paths.files}/${item.id}`, { state: { focusFiles: true } })
    else if (item.kind === 'file' && item.readable) setViewerId(item.id)
    else setPanelId(item.id)
  }

  const showDetails = (item: FileItem) => {
    setViewerId(null)
    setSelection(isMobile ? emptySelection : selectOnly(item.id))
    setPanelId(item.id)
  }

  const clearSelection = () => {
    setSelection(clear(selection))
    setPanelId(null)
  }

  const actions = useFileActions({ isTrash, onOpen: open, onDetails: showDetails })
  const cursorItem = find(selection.active)
  /** The vault with the keyboard cursor; a selection of files comes first. */
  const cursorVault = selected.length === 0 && cursorItem?.safe ? toSummary(cursorItem) : null
  const menuActions = ([item, ...others]: readonly FileItem[]) => {
    if (!item) return []
    return item.safe ? vaultActions.actionsFor(toSummary(item)) : actions.actionsFor([item, ...others])
  }

  const openMenu = (item: FileItem, anchor: MenuAnchor) =>
    setMenu({ items: selection.ids.has(item.id) ? selected : [item], anchor })

  const renderContent = () => {
    // Entries that appear later would move the others away from the pointer.
    if (!state || state.status === 'loading' || (showsVaults && vaults.status === 'loading')) {
      return isGrid ? <GridSkeleton label={t('files.loadingFiles')} /> : <ListSkeleton label={t('files.loadingFiles')} />
    }
    if (state.status === 'error') {
      return <ErrorState title={t('files.loadFailed')} description={describeError(state.error)} onRetry={reload} />
    }
    if (items.length === 0) {
      if (!isSearch) return empty(actions)
      return <EmptyState icon={SearchIcon} title={t('files.nothingFound')} description={t('files.noNameContains', { text: searchText })} />
    }
    return (
      <>
        <FileToolbar
          total={items.length}
          selected={selected.length}
          actions={actions.actionsFor(selected)}
          onClear={clearSelection}
          view={isGrid ? 'grid' : 'list'}
          onViewChange={(view) => setIsGrid(view === 'grid')}
          sort={sort}
          onSort={changeSort}
        />
        <FileCollection
          label={isSearch ? t('files.searchResults') : label}
          items={items}
          view={isGrid ? 'grid' : 'list'}
          selection={selection}
          onSelectionChange={setSelection}
          onActivate={(item) => setPanelId(item.safe ? null : item.id)}
          onOpen={open}
          onMenu={openMenu}
          onRename={() => (cursorVault ? vaultActions.startRename(cursorVault) : actions.startRename(selected))}
          onDelete={() => (cursorVault ? vaultActions.startDelete(cursorVault) : actions.startDelete(selected))}
          onClear={clearSelection}
          sort={sort}
          onSort={changeSort}
          autoFocus={(location.state as { focusFiles?: boolean } | null)?.focusFiles ?? false}
          {...(isTrash ? { detailOf: timeLeft } : locationOf && { detailOf: locationOf })}
        />
      </>
    )
  }

  const [firstInMenu] = menu?.items ?? []
  const menuTitle = menu?.items.length === 1 ? (firstInMenu?.label ?? '') : t('common.items', { count: menu?.items.length ?? 0 })
  return (
    // Leaves room for the floating transfer panel below the last row.
    <Box sx={{ pb: 10 }}>
      <TopBarContent>
        <SearchField value={search} onChange={setSearch} label={searchLabel ?? t('files.searchFiles')} />
      </TopBarContent>
      {header(actions)}
      {showsVaults && vaults.status === 'error' && <SafeListError />}
      {renderContent()}
      <ActionMenu
        open={menu !== null}
        onClose={() => setMenu(null)}
        title={menuTitle}
        actions={menu ? menuActions(menu.items) : []}
        {...(menu && ('element' in menu.anchor ? { anchorEl: menu.anchor.element } : { anchorPosition: menu.anchor }))}
      />
      <DetailsPanel
        item={panelItem}
        location={panelItem ? locationOf?.(panelItem) : undefined}
        timeLeft={panelItem && isTrash ? timeLeft(panelItem) : undefined}
        isTrash={isTrash}
        showPreview={viewerItem === null}
        onOpen={open}
        onClose={() => setPanelId(null)}
      />
      <FileViewer
        item={viewerItem?.readable ? viewerItem : null}
        actions={viewerItem ? actions.actionsFor([viewerItem]).filter((action) => action.id !== 'open') : []}
        onClose={() => setViewerId(null)}
      />
      {actions.dialogs}
      {vaultActions.dialogs}
    </Box>
  )
}
