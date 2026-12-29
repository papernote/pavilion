import { getDocument, GlobalWorkerOptions, type PDFDocumentLoadingTask } from 'pdfjs-dist'
import workerUrl from 'pdfjs-dist/build/pdf.worker.min.mjs?url'

GlobalWorkerOptions.workerSrc = workerUrl

const urls = {
  cMapUrl: import.meta.glob<string>('/node_modules/pdfjs-dist/cmaps/*.bcmap', { query: '?url', import: 'default' }),
  standardFontDataUrl: import.meta.glob<string>('/node_modules/pdfjs-dist/standard_fonts/*.{pfb,ttf}', {
    query: '?url',
    import: 'default',
  }),
  wasmUrl: import.meta.glob<string>('/node_modules/pdfjs-dist/wasm/{jbig2,openjpeg,qcms_bg}.wasm', {
    query: '?url',
    import: 'default',
  }),
}

/** Maps the names PDF.js asks for to the hashed files of this build. */
class BundledDataFactory {
  async fetch({ kind, filename }: { kind: keyof typeof urls; filename: string }): Promise<Uint8Array> {
    const entry = Object.entries(urls[kind]).find(([path]) => path.endsWith(`/${filename}`))
    if (!entry) throw new Error(`Unknown PDF resource ${filename}`)
    const response = await fetch(await entry[1]())
    if (!response.ok) throw new Error(`Could not load ${filename}`)
    return new Uint8Array(await response.arrayBuffer())
  }
}

/** Embedded scripts and XFA forms never run, and nothing is requested from other addresses. */
export function openPdf(data: ArrayBuffer): PDFDocumentLoadingTask {
  return getDocument({
    data,
    enableXfa: false,
    useWorkerFetch: false,
    BinaryDataFactory: BundledDataFactory,
    maxImageSize: 64 * 1024 * 1024,
    disableWorkerRendering: true,
  })
}
