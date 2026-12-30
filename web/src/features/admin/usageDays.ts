import type { Column } from '@/components/admin/DataTable'
import { currentLanguage } from '@/i18n'
import type { UsageDay } from '@/services/api/types'

const DAYS = 30
const DAY = 86_400_000

export const dayColumns: Column<UsageDay>[] = [
  { id: 'day', label: 'admin.columnDay', render: ({ day }) => day },
  {
    id: 'requests',
    label: 'admin.columnRequests',
    align: 'right',
    render: ({ requests }) => requests.toLocaleString(currentLanguage()),
  },
  {
    id: 'denied',
    label: 'admin.columnDenied',
    align: 'right',
    render: ({ denied }) => denied.toLocaleString(currentLanguage()),
  },
]

/** The server leaves out days without requests; the result is the last 30 UTC days, oldest first. */
export function fillDays(days: readonly UsageDay[], now = Date.now()): UsageDay[] {
  const known = new Map(days.map((entry) => [entry.day, entry]))
  return Array.from({ length: DAYS }, (_, index) => {
    const day = new Date(now - (DAYS - 1 - index) * DAY).toISOString().slice(0, 10)
    return known.get(day) ?? { day, requests: 0, denied: 0 }
  })
}
