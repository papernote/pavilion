import SearchIcon from '@mui/icons-material/SearchOffOutlined'
import SafeIcon from '@mui/icons-material/LockOutlined'
import Alert from '@mui/material/Alert'
import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import { useCallback, useDeferredValue, useEffect, useMemo, useState } from 'react'
import { useLocation, useNavigate } from 'react-router'
import { paths } from '@/app/paths'
import { ActionMenu, ActionMenuButton } from '@/components/common/ActionMenu'
import { PageHeader } from '@/components/common/PageHeader'
import { SearchField } from '@/components/common/SearchField'
import { EmptyState } from '@/components/common/StateMessage'
import { FileCollection, type MenuAnchor } from '@/components/files/FileCollection'
import { FileToolbar } from '@/components/files/FileToolbar'
import { FolderBreadcrumbs } from '@/components/files/FolderBreadcrumbs'
import { TopBarContent } from '@/components/layout/TopBar'
import { DetailsPanel } from '@/components/preview/DetailsPanel'
import { FileViewer } from '@/components/preview/FileViewer'
import { NewButton } from '@/components/uploads/NewButton'
import { type FileItem, updateItem } from '@/features/files/item'
import { toDisplayName } from '@/features/files/names'
import { clear, emptySelection, prune, selectOnly } from '@/features/files/selection'
import { searchItems, type SortKey, sortItems } from '@/features/files/sort'
import { useStoredSort } from '@/features/files/useStoredSort'
import { toItem } from '@/features/safes/safeFiles'
import { childrenOf, describeEntry, folderSizes, pathTo } from '@/features/safes/safeIndex'
import { type OpenSafe, safeSessions } from '@/features/safes/safeSession'
import { safeUploads } from '@/features/safes/safeUploads'
import { useSafeActions } from '@/features/safes/useSafeActions'
import { useVaultActions } from '@/features/safes/useVaultActions'
import type { Collected } from '@/features/uploads/collect'
import { useUploadTarget } from '@/features/uploads/uploadTarget'
import { useIsMobile } from '@/hooks/useIsMobile'
import { useStoredFlag } from '@/hooks/useStoredFlag'
import { useT } from '@/i18n'

const REFRESH_AFTER = 30_000

/** Changes made on other devices appear when the user opens the page or comes back to it. */
function useSafeRefresh(safeId: string) {
  useEffect(() => {
    let last = 0
    const refresh = () => {
      if (document.visibilityState !== 'visible' || Date.now() - last < REFRESH_AFTER) return
      last = Date.now()
      void safeSessions.update(safeId).catch(() => undefined)
    }
    refresh()
    document.addEventListener('visibilitychange', refresh)
    window.addEventListener('focus', refresh)
    return () => {
      document.removeEventListener('visibilitychange', refresh)
      window.removeEventListener('focus', refresh)
    }
  }, [safeId])
}

/** The open folder is kept in the history state, because the server would see an address when the page is reloaded. */
interface SafeLocation {
  folderId?: string
}

/** Render it only while the vault is unlocked. */
export function SafeBrowser({ safe }: { safe: OpenSafe }) {
  const location = useLocation()
  const path = pathTo(safe.tree, (location.state as SafeLocation | null)?.folderId ?? null)
  const folderId = path.at(-1)?.id ?? null
  useSafeRefresh(safe.id)
  return <SafeFolder key={folderId} safe={safe} folderId={folderId} />
}

function SafeFolder({ safe, folderId }: { safe: OpenSafe; folderId: string | null }) {
  const t = useT()
  const navigate = useNavigate()
  const isMobile = useIsMobile()
  const { id: safeId, tree } = safe
  const [isGrid, setIsGrid] = useStoredFlag('pavilion-files-grid')
  const [sort, setSort] = useStoredSort()
  const [search, setSearch] = useState('')
  const [rawSelection, setSelection] = useState(emptySelection)
  const [panelId, setPanelId] = useState<string | null>(null)
  const [viewerId, setViewerId] = useState<string | null>(null)
  const [menu, setMenu] = useState<{ items: readonly FileItem[]; anchor: MenuAnchor } | null>(null)
  const searchText = useDeferredValue(search.trim())
  const isSearch = searchText !== ''

  const path = pathTo(tree, folderId)
  const vaultName = toDisplayName(safe.name)
  const folderName = path.at(-1)?.name
  const title = folderName === undefined ? vaultName : toDisplayName(folderName)
  const items = useMemo(() => {
    const sizes = folderSizes(tree)
    const listed = (isSearch ? Array.from(tree.values()) : childrenOf(tree, folderId)).map((entry) => {
      const item = toItem(safeId, entry)
      return entry.file ? item : updateItem(item, { size: sizes.get(entry.id) ?? 0 })
    })
    return sortItems(isSearch ? searchItems(listed, searchText) : listed, sort)
    // The order by type depends on the language.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tree, safeId, folderId, isSearch, searchText, sort, t])
  const selection = useMemo(() => prune(rawSelection, items.map((item) => item.id)), [rawSelection, items])
  const selected = useMemo(() => items.filter((item) => selection.ids.has(item.id)), [items, selection])
  const locationOf = (item: FileItem) => [vaultName, ...pathTo(tree, item.parentId).map(({ name }) => toDisplayName(name))].join(' / ')

  const upload = useCallback((collected: Collected) => safeUploads.addLocal(safeId, collected, folderId), [safeId, folderId])
  useUploadTarget(null, title, upload)

  const openFolder = (id: string | null) => void navigate(`${paths.vault}/${safeId}`, { state: id === null ? null : { folderId: id } })
  const open = (item: FileItem) => (item.kind === 'folder' ? openFolder(item.id) : setViewerId(item.id))
  const showDetails = (item: FileItem) => {
    setViewerId(null)
    setSelection(isMobile ? emptySelection : selectOnly(item.id))
    setPanelId(item.id)
  }
  const clearSelection = () => {
    setSelection(clear(selection))
    setPanelId(null)
  }
  const actions = useSafeActions({ safe, folderId, onOpen: open, onDetails: showDetails })
  const vaultActions = useVaultActions()

  const changeSort = (key: SortKey) => setSort({ key, direction: sort.key === key && sort.direction === 'asc' ? 'desc' : 'asc' })
  const find = (id: string | null) => items.find((item) => item.id === id) ?? null
  const panelItem = find(panelId)
  const viewerItem = find(viewerId)
  const [firstInMenu] = menu?.items ?? []
  const menuTitle = menu?.items.length === 1 ? (firstInMenu?.label ?? '') : t('common.items', { count: menu?.items.length ?? 0 })

  return (
    // Leaves room for the floating transfer panel below the last row.
    <Box sx={{ pb: 10 }}>
      <TopBarContent>
        <SearchField value={search} onChange={setSearch} label={t('safes.search')} />
      </TopBarContent>
      <PageHeader
        title={title}
        documentTitle={t('safes.vault')}
        breadcrumbs={
          <FolderBreadcrumbs
            path={[{ id: safeId, label: vaultName }, ...path.map(({ id, name }) => ({ id, label: toDisplayName(name) }))]}
            onOpen={(id) => (id === null ? void navigate(paths.files) : openFolder(id === safeId ? null : id))}
          />
        }
        actions={
          <>
            {!isMobile && (
              <Button variant="outlined" color="inherit" startIcon={<SafeIcon />} onClick={() => safeSessions.lock(safeId)}>
                {t('safes.lockNow')}
              </Button>
            )}
            <NewButton onUpload={upload} onNewFolder={actions.startCreate} />
            <ActionMenuButton
              label={t('safes.more')}
              actions={vaultActions.actionsFor(safe).filter(({ id }) => id !== 'open' && (isMobile || id !== 'lock'))}
            />
          </>
        }
      />
      {safe.isRolledBack && (
        <Alert severity="warning" variant="outlined" sx={{ mb: 2 }}>
          {t('safes.oldVersion')}
        </Alert>
      )}
      {items.length === 0 ? (
        isSearch ? (
          <EmptyState icon={SearchIcon} title={t('files.nothingFound')} description={t('files.noNameContains', { text: searchText })} />
        ) : (
          <EmptyState icon={SafeIcon} title={folderId === null ? t('safes.empty') : t('files.folderEmpty')} description={t('safes.emptyHint')} />
        )
      ) : (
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
            label={isSearch ? t('files.searchResults') : title}
            items={items}
            view={isGrid ? 'grid' : 'list'}
            selection={selection}
            onSelectionChange={setSelection}
            onActivate={(item) => setPanelId(item.id)}
            onOpen={open}
            onMenu={(item, anchor) => setMenu({ items: selection.ids.has(item.id) ? selected : [item], anchor })}
            onRename={() => actions.startRename(selected)}
            onDelete={() => actions.startDelete(selected)}
            onClear={clearSelection}
            sort={sort}
            onSort={changeSort}
            {...(isSearch && { detailOf: locationOf })}
          />
        </>
      )}
      <ActionMenu
        open={menu !== null}
        onClose={() => setMenu(null)}
        title={menuTitle}
        actions={menu ? actions.actionsFor(menu.items) : []}
        {...(menu && ('element' in menu.anchor ? { anchorEl: menu.anchor.element } : { anchorPosition: menu.anchor }))}
      />
      <DetailsPanel
        item={panelItem}
        location={panelItem && isSearch ? locationOf(panelItem) : undefined}
        isTrash={false}
        showPreview={viewerItem === null}
        onOpen={open}
        onClose={() => setPanelId(null)}
        onDescribe={(item, description) => safeSessions.change(safeId, describeEntry(item.id, description))}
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
