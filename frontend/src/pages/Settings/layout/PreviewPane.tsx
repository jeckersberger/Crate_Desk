import { useEffect, useRef, useState } from 'react'
import axios from 'axios'
import { documentLayouts } from '../../../services/documentLayout'
import type { LayoutSettings } from '../../../types/documentLayout'

const DELAY = 600

/** Echtes PDF vom Server mit Beispieldaten; neu, sobald kurz nichts mehr geändert wurde. */
export function PreviewPane({ document, language, label, settings, logoVersion }: { document: string; language: string; label: string; settings: LayoutSettings; logoVersion: number }) {
  const pages = useRef<HTMLDivElement>(null)
  const started = useRef(false)
  const [busy, setBusy] = useState(true)
  const [problem, setProblem] = useState('')
  const [file, setFile] = useState('')

  useEffect(() => {
    const abort = new AbortController()
    const show = async () => {
      started.current = true
      try {
        const pdf = await documentLayouts.preview(document, language, settings, abort.signal)
        if (abort.signal.aborted) return
        setFile(URL.createObjectURL(pdf))
        const { pdfPages } = await import('./pdfPages')
        const drawn = await pdfPages(pdf, pages.current?.clientWidth ?? 600)
        if (abort.signal.aborted) return
        pages.current?.replaceChildren(...drawn)
        setProblem('')
      } catch (error) {
        if (abort.signal.aborted || axios.isCancel(error)) return
        setProblem(error instanceof Error && error.message.startsWith('Setting up fake worker') ? 'Dieser Browser kann die Vorschau hier nicht zeichnen.' : error instanceof Error ? error.message : 'Die Vorschau konnte nicht erstellt werden.')
      }
      setBusy(false)
    }
    setBusy(true)
    const timer = window.setTimeout(() => void show(), started.current ? DELAY : 0)
    return () => { window.clearTimeout(timer); abort.abort() }
  }, [document, language, settings, logoVersion])
  useEffect(() => () => { if (file) URL.revokeObjectURL(file) }, [file])

  return (
    <section className="layout-preview" aria-label="Vorschau" aria-busy={busy}>
      <div className="layout-preview__head">
        <h3>Vorschau: {label}</h3>
        <span role="status">{busy ? 'Wird aktualisiert …' : problem ? '' : 'Aktuell'}</span>
        {file && <a href={file} target="_blank" rel="noreferrer">Als PDF öffnen</a>}
      </div>
      {problem && <p className="sp-msg--error" role="alert">{problem}</p>}
      <div ref={pages} className="layout-preview__pages" />
      <p className="layout-hint">Mit erfundenem Kunden und erfundenen Positionen, aber Ihren eigenen Firmendaten.</p>
    </section>
  )
}
