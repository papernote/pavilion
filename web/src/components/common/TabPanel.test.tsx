import { act, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { renderUi, wrapUi } from '@/test/utils'
import { ListSkeleton } from './Skeletons'
import { TabPanel } from './TabPanel'

type Tab = 'first' | 'second'

const panels = (value: Tab, loading: boolean) => (
  <TabPanel value={value} name="test">
    {(tab) => (tab === 'second' && loading ? <ListSkeleton /> : <p>Content of {tab}</p>)}
  </TabPanel>
)
const visible = () => screen.getAllByRole('tabpanel').map((panel) => panel.id)
const wait = (time: number) =>
  act(() => {
    vi.advanceTimersByTime(time)
  })

beforeEach(() => vi.useFakeTimers())
afterEach(() => vi.useRealTimers())

it('keeps the previous tab until the next one has loaded', () => {
  const { rerender } = renderUi(panels('first', false))
  rerender(wrapUi(panels('second', true)))
  wait(100)
  expect(visible()).toEqual(['test-panel-first'])

  rerender(wrapUi(panels('second', false)))
  expect(visible()).toEqual(['test-panel-second'])
  expect(screen.queryByText('Content of first')).toBeNull()
})

it('switches at once when nothing has to load', () => {
  const { rerender } = renderUi(panels('first', false))
  rerender(wrapUi(panels('second', false)))
  expect(visible()).toEqual(['test-panel-second'])
})

it('shows a placeholder when loading takes longer', () => {
  const { rerender } = renderUi(panels('first', false))
  rerender(wrapUi(panels('second', true)))
  wait(200)
  expect(visible()).toEqual(['test-panel-second'])
  expect(screen.getByRole('status')).not.toBeEmptyDOMElement()
})

it('returns to the previous tab without waiting', () => {
  const { rerender } = renderUi(panels('first', false))
  rerender(wrapUi(panels('second', true)))
  rerender(wrapUi(panels('first', true)))
  wait(200)
  expect(visible()).toEqual(['test-panel-first'])
})
