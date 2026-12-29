import { type PlainMessageKey, t } from '@/i18n'
import type { TokenScope } from '@/services/api/types'

export const SCOPES: { scope: TokenScope; label: PlainMessageKey; description: PlainMessageKey }[] = [
  { scope: 'files:read', label: 'tokens.readFiles', description: 'tokens.readFilesHelp' },
  { scope: 'files:write', label: 'tokens.writeFiles', description: 'tokens.writeFilesHelp' },
  { scope: 'files:delete', label: 'tokens.deleteFiles', description: 'tokens.deleteFilesHelp' },
  { scope: 'folders:write', label: 'tokens.writeFolders', description: 'tokens.writeFoldersHelp' },
  { scope: 'shares:read', label: 'tokens.readShares', description: 'tokens.readSharesHelp' },
  { scope: 'shares:write', label: 'tokens.writeShares', description: 'tokens.writeSharesHelp' },
]

/** Falls back to the raw name for scopes of newer servers. */
export function scopeLabel(scope: TokenScope): string {
  const known = SCOPES.find((entry) => entry.scope === scope)
  return known ? t(known.label) : scope
}
