import { getDocument, GlobalWorkerOptions } from 'pdfjs-dist/legacy/build/pdf.mjs'
import PdfWorker from 'pdfjs-dist/legacy/build/pdf.worker.mjs?worker'

/** Zeichnet jede Seite auf eine eigene Fläche. Handys zeigen eingebettete PDFs sonst gar nicht an. */
export async function pdfPages(file: Blob, width: number): Promise<HTMLCanvasElement[]> {
  GlobalWorkerOptions.workerPort ??= new PdfWorker()
  const loading = getDocument({ data: await file.arrayBuffer(), isEvalSupported: false })
  try {
    const pdf = await loading.promise
    const pages: HTMLCanvasElement[] = []
    for (let number = 1; number <= pdf.numPages; number++) {
      const page = await pdf.getPage(number)
      const scale = Math.max(width, 320) * Math.min(window.devicePixelRatio || 1, 2) / page.getViewport({ scale: 1 }).width
      const viewport = page.getViewport({ scale })
      const canvas = document.createElement('canvas')
      canvas.width = Math.round(viewport.width)
      canvas.height = Math.round(viewport.height)
      canvas.setAttribute('role', 'img')
      canvas.setAttribute('aria-label', `Vorschau, Seite ${number} von ${pdf.numPages}`)
      const canvasContext = canvas.getContext('2d')
      if (!canvasContext) throw new Error('Keine Zeichenfläche verfügbar')
      await page.render({ canvasContext, viewport }).promise
      pages.push(canvas)
    }
    return pages
  } finally {
    await loading.destroy()
  }
}
