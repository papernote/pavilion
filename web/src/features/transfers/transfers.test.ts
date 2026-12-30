import { expect, it } from 'vitest'
import type { UploadItem } from '@/features/uploads/uploadQueue'
import { t } from '@/i18n'
import { summarize, uploadRow } from './transfers'

const upload = (id: string, status: UploadItem['status'], sent: number, batch = 'new'): UploadItem => ({
  id, batch, name: `${id}.pdf`, size: 100, modified: 0, sent, status, waiting: false, error: null, conflict: null, replaced: false, background: false,
})
const summaryOf = (...uploads: UploadItem[]) => summarize(uploads, [], uploads.map((item) => uploadRow(item, t)), t)

it('keeps the total progress when one file of an upload finishes', () => {
  expect(summaryOf(upload('a', 'uploading', 100), upload('b', 'queued', 0)).progress).toBe(50)
  expect(summaryOf(upload('a', 'done', 100), upload('b', 'queued', 0)).progress).toBe(50)
})

it('does not count files of earlier uploads', () => {
  expect(summaryOf(upload('a', 'done', 100, 'old'), upload('b', 'uploading', 20))).toMatchObject({ state: 'active', progress: 20, total: 100 })
})

it('shows problems before success once nothing is running', () => {
  expect(summaryOf(upload('a', 'done', 100), upload('b', 'failed', 0)).state).toBe('attention')
  expect(summaryOf(upload('a', 'done', 100)).state).toBe('done')
})
