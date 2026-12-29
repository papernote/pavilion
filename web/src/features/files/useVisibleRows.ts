import { type RefObject, useLayoutEffect, useState } from 'react'

const OVERSCAN = 6
/** Used where nothing is laid out, for example in tests. */
const FALLBACK_WIDTH = 800

function scrollerOf(element: HTMLElement): HTMLElement {
  for (let parent = element.parentElement; parent; parent = parent.parentElement) {
    if (/auto|scroll/.test(getComputedStyle(parent).overflowY)) return parent
  }
  return document.documentElement
}

const viewHeight = (scroller: HTMLElement) => scroller.clientHeight || window.innerHeight
const offsetIn = (scroller: HTMLElement, element: HTMLElement) =>
  element.getBoundingClientRect().top - scroller.getBoundingClientRect().top

/** Tracks which fixed-height rows are near the visible part of the scrolling page. */
export function useVisibleRows(container: RefObject<HTMLElement | null>, rowHeight: number) {
  const [view, setView] = useState({ first: 0, last: 30, width: FALLBACK_WIDTH, page: 10 })

  useLayoutEffect(() => {
    const element = container.current
    if (!element) return
    const scroller = scrollerOf(element)
    const measure = () => {
      const top = offsetIn(scroller, element)
      const height = viewHeight(scroller)
      const next = {
        first: Math.max(0, Math.floor(-top / rowHeight) - OVERSCAN),
        last: Math.max(0, Math.ceil((height - top) / rowHeight)) + OVERSCAN,
        width: element.clientWidth || FALLBACK_WIDTH,
        page: Math.max(1, Math.floor(height / rowHeight) - 1),
      }
      setView((previous) => {
        const same =
          previous.first === next.first && previous.last === next.last && previous.width === next.width && previous.page === next.page
        return same ? previous : next
      })
    }
    measure()
    scroller.addEventListener('scroll', measure, { passive: true })
    const observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(measure)
    observer?.observe(element)
    observer?.observe(scroller)
    return () => {
      scroller.removeEventListener('scroll', measure)
      observer?.disconnect()
    }
  }, [container, rowHeight])

  const scrollToRow = (row: number, coveredTop: number) => {
    const element = container.current
    if (!element) return
    const scroller = scrollerOf(element)
    const top = offsetIn(scroller, element) + row * rowHeight
    const height = viewHeight(scroller)
    if (top < coveredTop) scroller.scrollTop += top - coveredTop
    else if (top + rowHeight > height) scroller.scrollTop += top + rowHeight - height
  }

  return { ...view, scrollToRow }
}
