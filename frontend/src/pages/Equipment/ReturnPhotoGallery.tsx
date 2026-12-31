import { useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useAuthStore } from '../../stores/authStore'
import { isIssuePhoto, returnPhotos, type ReturnPhoto, type PhotoScope } from '../../services/returnPhotos'
import { rentalError } from '../../services/projectRental'
import { AvailabilityProjectLink } from './AvailabilityProjectLink'
import './ReturnPhotoGallery.scss'
const time = (value: string) => new Date(value).toLocaleString('de-DE')
export function ReturnPhotoGallery({ equipmentId, projectId }: PhotoScope) {
  const session = useAuthStore(s => `${s.sessionId}:${s.tenantId}:${s.user?.id}:${!!s.token}`)
  return <Gallery key={`${session}:${equipmentId}:${projectId}`} equipmentId={equipmentId} projectId={projectId} session={session} />
}
function Gallery({ equipmentId, projectId, session }: PhotoScope & { session: string }) {
  const [page, setPage] = useState(1), [filter, setFilter] = useState(projectId)
  const scope = { ...(equipmentId ? { equipmentId } : {}), ...(filter ? { projectId: filter } : {}) }
  const data = useQuery({ queryKey: ['return-photos', session, equipmentId, filter, page], queryFn: ({ signal }) => returnPhotos.list(scope, page, signal), retry: false, gcTime: 0 })
  const result = !data.error && !data.isFetching ? data.data : undefined
  return <section className="detail-card returnPhotos" aria-label="Fotos aus Ausgabe und Rückgabe"><header><div><h2>Fotos aus Ausgabe und Rückgabe</h2><p>Originalbilder zur bestätigten Buchung. Bild und Vermerk bleiben unverändert gespeichert.</p></div><button disabled={data.isFetching} onClick={() => void data.refetch()}>Fotos neu laden</button></header>
    {filter && <p className="photoFilter">Projektfilter: <AvailabilityProjectLink projectId={filter} />{!projectId && <button onClick={() => { setFilter(undefined); setPage(1) }}>Alle Projekte zeigen</button>}</p>}
    {data.isFetching && <p role="status">Fotos werden geladen…</p>}{data.error && <p role="alert">{rentalError(data.error)} Bitte erneut laden.</p>}
    {result && <>{result.total === 0 ? <p>Keine Fotos für diese Auswahl gespeichert.</p> : result.photos.length === 0 ? <p>Diese Seite ist nicht mehr vorhanden. Bitte zur ersten Seite wechseln.</p> : <div className="returnPhotoList">{result.photos.map(photo => <article key={photo.id} className="returnPhotoEntry"><PhotoImage photo={photo} /><div className="returnPhotoContext"><h3>{isIssuePhoto(photo) ? 'Ausgabe' : 'Rückgabe'} {time(photo.occurred_at)}</h3><p><AvailabilityProjectLink projectId={photo.project_id} /></p><dl>{isIssuePhoto(photo) ? <div><dt>Ausgegeben</dt><dd>{photo.quantity}</dd></div> : <><div><dt>Zurückgegeben</dt><dd>{photo.quantity} · {photo.disposition === 'damaged' ? 'Beschädigt / gesperrt' : 'Einsatzbereit'}</dd></div><div><dt>Zustandsbewertung</dt><dd>{photo.condition_rating === null ? 'Nicht angegeben' : `${photo.condition_rating} / 5`}</dd></div><div><dt>Rückgabevermerk</dt><dd className="returnPhotoNotes">{photo.condition_notes || 'Kein Vermerk erfasst.'}</dd></div></>}<div><dt>Foto gespeichert</dt><dd>{time(photo.created_at)}</dd></div></dl>
      {!projectId && !filter && <button onClick={() => { setFilter(photo.project_id); setPage(1) }}>Nur dieses Projekt</button>}
      <details><summary>Belegangaben</summary><dl><div><dt>Buchungsbeleg</dt><dd>{photo.event_id}</dd></div><div><dt>Equipment</dt><dd>{photo.equipment_id}</dd></div><div><dt>Hochgeladen durch</dt><dd>{photo.uploaded_by}</dd></div><div><dt>Bildkennung</dt><dd>{photo.id}</dd></div><div><dt>Original</dt><dd>{photo.width} × {photo.height} Pixel · {Math.ceil(photo.byte_size / 1024)} KB</dd></div><div><dt>Prüfsumme (SHA-256)</dt><dd>{photo.sha256}</dd></div></dl></details></div></article>)}</div>}
      {result.total > 0 && <nav className="photoPagination" aria-label="Fotoseiten"><button disabled={page === 1} onClick={() => setPage(page - 1)}>Vorige Fotoseite</button><span>Seite {page} von {Math.max(1, Math.ceil(result.total / result.perPage))} · {result.total} Fotos</span><button disabled={page * result.perPage >= result.total} onClick={() => setPage(page + 1)}>Nächste Fotoseite</button>{!result.photos.length && <button onClick={() => setPage(1)}>Erste Fotoseite</button>}</nav>}
    </>}
  </section>
}
export function PhotoImage({ photo, onReady }: { photo: ReturnPhoto; onReady?: (id: string, ready: boolean) => void }) {
  const [url, setUrl] = useState(''), [error, setError] = useState(''), [attempt, setAttempt] = useState(0), [open, setOpen] = useState(false)
  useEffect(() => {
    const controller = new AbortController(); let active = true, localUrl = ''
    setUrl(''); setError(''); setOpen(false); onReady?.(photo.id, false)
    void returnPhotos.content(photo, controller.signal).then(blob => { if (active) { localUrl = URL.createObjectURL(blob); setUrl(localUrl) } }).catch(e => { if (active) setError(rentalError(e)) })
    return () => { active = false; controller.abort(); if (localUrl) URL.revokeObjectURL(localUrl); onReady?.(photo.id, false) }
  }, [photo, attempt, onReady])
  const alt = isIssuePhoto(photo) ? `Foto der Ausgabe vom ${time(photo.occurred_at)}` : `Foto der Rückgabe vom ${time(photo.occurred_at)}`
  return <div className="returnPhotoImage">{error ? <><p role="alert">{error}</p><button onClick={() => setAttempt(attempt + 1)}>Bild erneut laden</button></> : !url ? <p role="status">Geschütztes Originalbild wird geladen…</p> : <><button className="photoPreviewButton" onClick={() => setOpen(true)} aria-label={`Originalbild öffnen: ${time(photo.occurred_at)}`}><img src={url} alt={alt} onLoad={() => onReady?.(photo.id, true)} onError={() => { onReady?.(photo.id, false); setError('Das gespeicherte Bild konnte nicht dargestellt werden.') }} /></button><button onClick={() => setOpen(true)}>Originalbild öffnen</button>{open && <PhotoViewer url={url} alt={alt} close={() => setOpen(false)} />}</>}</div>
}
function PhotoViewer({ url, alt, close }: { url: string; alt: string; close: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null), [originalSize, setOriginalSize] = useState(false)
  useEffect(() => { const node = dialog.current; node?.showModal(); return () => node?.close() }, [])
  return <dialog ref={dialog} className="returnPhotoViewer" aria-label="Originalfoto" onCancel={close}><header><h2>{alt}</h2><button autoFocus onClick={close}>Bild schließen</button></header><label><input type="checkbox" checked={originalSize} onChange={e => setOriginalSize(e.target.checked)} />Originalgröße anzeigen (scrollbar)</label><div className={originalSize ? 'photoViewport originalSize' : 'photoViewport'}><img src={url} alt={alt} /></div></dialog>
}
