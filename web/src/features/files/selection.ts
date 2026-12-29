export interface Selection {
  ids: ReadonlySet<string>
  /** Where a range starts. */
  anchor: string | null
  /** The item with the keyboard cursor, which may be unselected. */
  active: string | null
}

export const emptySelection: Selection = { ids: new Set(), anchor: null, active: null }

export interface Modifiers {
  /** Ctrl, or Command on a Mac. */
  toggle?: boolean
  range?: boolean
}

export const selectOnly = (id: string): Selection => ({ ids: new Set([id]), anchor: id, active: id })

export function toggle(selection: Selection, id: string): Selection {
  const ids = new Set(selection.ids)
  if (!ids.delete(id)) ids.add(id)
  return { ids, anchor: id, active: id }
}

function selectRange(selection: Selection, order: readonly string[], id: string, keep: boolean): Selection {
  const from = selection.anchor === null ? -1 : order.indexOf(selection.anchor)
  const to = order.indexOf(id)
  if (from < 0 || to < 0) return selectOnly(id)
  const range = order.slice(Math.min(from, to), Math.max(from, to) + 1)
  return { ids: new Set(keep ? [...selection.ids, ...range] : range), anchor: selection.anchor, active: id }
}

export function select(
  selection: Selection,
  order: readonly string[],
  id: string,
  { toggle: toggles = false, range = false }: Modifiers = {},
): Selection {
  if (range) return selectRange(selection, order, id, toggles)
  return toggles ? toggle(selection, id) : selectOnly(id)
}

export function selectAll(selection: Selection, order: readonly string[]): Selection {
  return { ids: new Set(order), anchor: selection.anchor ?? order[0] ?? null, active: selection.active ?? order[0] ?? null }
}

export const clear = (selection: Selection): Selection => ({ ids: new Set(), anchor: null, active: selection.active })

/** Moves the cursor to an index: plain moves select, toggle moves only the cursor, range extends. */
export function moveTo(
  selection: Selection,
  order: readonly string[],
  index: number,
  { toggle: toggles = false, range = false }: Modifiers = {},
): Selection {
  const id = order[Math.max(0, Math.min(order.length - 1, index))]
  if (id === undefined) return selection
  if (range) return selectRange(selection, order, id, toggles)
  return toggles ? { ...selection, active: id } : selectOnly(id)
}

/** Drops items that are no longer listed. */
export function prune(selection: Selection, order: readonly string[]): Selection {
  const present = new Set(order)
  const keep = (id: string | null) => (id !== null && present.has(id) ? id : null)
  const ids = Array.from(selection.ids).filter((id) => present.has(id))
  const anchor = keep(selection.anchor)
  const active = keep(selection.active)
  if (ids.length === selection.ids.size && anchor === selection.anchor && active === selection.active) return selection
  return { ids: new Set(ids), anchor, active }
}
