import { useState } from 'react'
import { useSession } from '@/app/session'
import { useAction } from '@/hooks/useAction'
import { t } from '@/i18n'
import { AccountError, ChangeNotAppliedError, isNotApplied, VaultChangedError } from '@/services/auth/errors'

export type ChangeStage = 'form' | 'recovery-key' | 'sending' | 'unknown' | 'done'

type Progress = (done: number, total: number) => void

export interface CredentialChange<P> {
  prepare: () => Promise<P>
  send: (prepared: P, onProgress: Progress) => Promise<void>
  /** Runs after a lost answer: finds out what happened and completes the change. */
  resolve: (prepared: P, onProgress: Progress) => Promise<void>
}

/** Drives changes that prepare keys, may show a new recovery key, and only then tell the server. */
export function useCredentialChange<P extends { recoveryKey?: string }>({ prepare, send, resolve }: CredentialChange<P>) {
  const { refresh } = useSession()
  const { busy, error, run } = useAction()
  const [stage, setStage] = useState<ChangeStage>('form')
  const [prepared, setPrepared] = useState<P | null>(null)
  const [progress, setProgress] = useState<number | null>(null)

  const attempt = async (value: P, request: CredentialChange<P>['send'], isRetry = false) => {
    setStage('sending')
    setProgress(null)
    try {
      await request(value, (done, total) => setProgress(total === 0 ? null : (done / total) * 100))
      setStage('done')
    } catch (cause) {
      // A failed check says nothing about the first request, which may even still be running.
      const isUnknown = isRetry ? !(cause instanceof ChangeNotAppliedError) : !isNotApplied(cause)
      setStage(isUnknown ? 'unknown' : 'form')
      if (cause instanceof VaultChangedError) refresh().catch(() => undefined)
      if (isUnknown && cause instanceof VaultChangedError) {
        throw new AccountError(t('settings.keysChangedMeanwhile'))
      }
      throw cause
    }
  }

  return {
    stage,
    busy,
    error,
    progress,
    recoveryKey: prepared?.recoveryKey,
    start: () =>
      void run(async () => {
        const value = await prepare()
        setPrepared(value)
        if (value.recoveryKey) setStage('recovery-key')
        else await attempt(value, send)
      }),
    confirm: () => {
      if (prepared) void run(() => attempt(prepared, send))
    },
    retry: () => {
      // The first attempt may have been applied, so only resolve may follow it.
      if (prepared) void run(() => attempt(prepared, resolve, true))
    },
  }
}

export type CredentialChangeState = ReturnType<typeof useCredentialChange>
