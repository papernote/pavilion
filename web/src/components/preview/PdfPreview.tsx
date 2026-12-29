import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import CircularProgress from '@mui/material/CircularProgress'
import Typography from '@mui/material/Typography'
import type { PDFDocumentProxy } from 'pdfjs-dist'
import { useEffect, useRef, useState } from 'react'
import { ErrorState } from '@/components/common/StateMessage'
import { openPdf } from '@/features/preview/pdf'
import { type PlainMessageKey, useT } from '@/i18n'

const MAX_CANVAS_PIXELS = 16_000_000
const A4_RATIO = 1.414
const PAGE_STEP = 100

function stopSignal() {
  const controller = new AbortController()
  return { signal: controller.signal, abort: () => controller.abort() }
}

interface PdfPageProps {
  document: PDFDocumentProxy
  number: number
}

function PdfPage({ document, number }: PdfPageProps) {
  const t = useT()
  const holder = useRef<HTMLDivElement>(null)
  const [visible, setVisible] = useState(false)
  const [ratio, setRatio] = useState(A4_RATIO)
  const [text, setText] = useState('')

  useEffect(() => {
    const element = holder.current
    if (!element) return
    const observer = new IntersectionObserver((entries) => setVisible(entries.at(-1)?.isIntersecting ?? false), {
      rootMargin: '600px 0px',
    })
    observer.observe(element)
    return () => observer.disconnect()
  }, [])

  useEffect(() => {
    const element = holder.current
    if (!visible || !element) return
    const { signal, abort } = stopSignal()
    const canvas = window.document.createElement('canvas')
    const draw = async () => {
      const page = await document.getPage(number)
      const { width, height } = page.getViewport({ scale: 1 })
      if (signal.aborted) return
      setRatio(height / width)
      const wanted = (element.clientWidth * window.devicePixelRatio) / width
      const scale = Math.min(wanted, Math.sqrt(MAX_CANVAS_PIXELS / (width * height)))
      const viewport = page.getViewport({ scale })
      canvas.width = Math.floor(viewport.width)
      canvas.height = Math.floor(viewport.height)
      canvas.style.cssText = 'display:block;width:100%;height:auto'
      canvas.setAttribute('aria-hidden', 'true')
      const task = page.render({ canvas, viewport })
      signal.addEventListener('abort', () => task.cancel())
      await task.promise
      signal.throwIfAborted()
      element.replaceChildren(canvas)
      const content = await page.getTextContent()
      signal.throwIfAborted()
      setText(content.items.map((item) => ('str' in item ? item.str : '')).join(' '))
    }
    // A page that fails stays blank while the others remain usable.
    draw().catch(() => undefined)
    return () => {
      abort()
      canvas.width = 0
      element.replaceChildren()
    }
  }, [document, number, visible])

  return (
    <Box component="section" aria-label={t('preview.page', { number: String(number) })}>
      <Box ref={holder} sx={{ bgcolor: '#ffffff', width: '100%', aspectRatio: `1 / ${ratio}`, overflow: 'hidden' }} />
      <p className="visually-hidden">{text}</p>
    </Box>
  )
}

interface PdfPreviewProps {
  blob: Blob
  /** Shows only this many pages. */
  maxPages?: number
}

export default function PdfPreview({ blob, maxPages = Infinity }: PdfPreviewProps) {
  const t = useT()
  const [document, setDocument] = useState<PDFDocumentProxy | null>(null)
  const [error, setError] = useState<PlainMessageKey | null>(null)
  const [limit, setLimit] = useState(PAGE_STEP)

  useEffect(() => {
    const { signal, abort } = stopSignal()
    const open = async () => {
      const data = await blob.arrayBuffer()
      if (signal.aborted) return
      const task = openPdf(data)
      signal.addEventListener('abort', () => void task.destroy())
      const opened = await task.promise
      signal.throwIfAborted()
      setDocument(opened)
    }
    open().catch((cause: unknown) => {
      if (signal.aborted) return
      const locked = cause instanceof Error && cause.name === 'PasswordException'
      setError(locked ? 'preview.pdfLocked' : 'preview.pdfFailed')
    })
    return abort
  }, [blob])

  if (error) return <ErrorState title={t('preview.none')} description={t(error)} />
  if (!document) {
    return (
      <Box sx={{ display: 'grid', placeItems: 'center', py: 6 }}>
        <CircularProgress size={28} aria-label={t('preview.openingPdf')} />
      </Box>
    )
  }
  const pages = Math.min(document.numPages, maxPages, limit)
  return (
    <Box sx={{ display: 'grid', gap: 2 }}>
      {Array.from({ length: pages }, (_, index) => (
        <PdfPage key={index} document={document} number={index + 1} />
      ))}
      {pages < document.numPages && (
        <Typography variant="caption" sx={{ color: 'text.secondary', textAlign: 'center' }}>
          {pages === 1
            ? t('preview.firstPageOf', { total: document.numPages })
            : t('preview.pagesOf', { last: pages, total: document.numPages })}
        </Typography>
      )}
      {pages < Math.min(document.numPages, maxPages) && (
        <Button variant="outlined" color="inherit" onClick={() => setLimit(limit + PAGE_STEP)}>
          {t('preview.showMorePages')}
        </Button>
      )}
    </Box>
  )
}
