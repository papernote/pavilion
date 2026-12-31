import { useEffect } from 'react'
import { useNotify } from '@/components/common/notifications'
import { nodeStore } from '@/features/files/nodeStore'
import { t } from '@/i18n'
import { shareTarget } from './describeShare'
import { describeNames } from './sharedItems'
import { shareUpdater, type UpdateResult } from './shareUpdates'

/** Keeps an upload of many files from starting a request for each of them. */
const SETTLE_TIME = 1000
const REFRESH_AFTER = 30_000

/** Shares new files in shared folders after changes here, and on opening those that came from other programs. */
export function useShareUpdater(): void {
  const notify = useNotify()
  useEffect(() => {
    let last = 0
    let timer: ReturnType<typeof setTimeout> | undefined
    const report = ({ added, incomplete }: UpdateResult) => {
      for (const { share, count, name } of added) {
        const names = describeNames([name ?? t('sharing.itemsUnnamed'), ...Array<string>(count - 1).fill('')])
        notify({ message: t('sharing.updatesAdded', { name: names, target: shareTarget(share) }), severity: 'info' })
      }
      for (const share of incomplete) {
        notify({ message: t('sharing.updatesLeftOutOf', { count: share.missing, target: shareTarget(share) }), severity: 'error', stays: true })
      }
    }
    const update = () => {
      last = Date.now()
      // A failed run is repeated by the next change or visit.
      shareUpdater.run().then(report, () => undefined)
    }
    const refresh = () => {
      if (document.visibilityState === 'visible' && Date.now() - last > REFRESH_AFTER) update()
    }
    const stopWatching = nodeStore.watch(() => {
      if (shareUpdater.getState().size === 0) return
      clearTimeout(timer)
      timer = setTimeout(update, SETTLE_TIME)
    })
    update()
    document.addEventListener('visibilitychange', refresh)
    window.addEventListener('focus', refresh)
    window.addEventListener('online', update)
    return () => {
      stopWatching()
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', refresh)
      window.removeEventListener('focus', refresh)
      window.removeEventListener('online', update)
    }
  }, [notify])
}
