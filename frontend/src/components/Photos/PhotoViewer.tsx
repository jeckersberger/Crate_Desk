import { useEffect, useRef } from 'react'
import { ChevronLeft, ChevronRight, X } from 'lucide-react'
import type { Photo } from '../../services/photos'
import { usePhoto } from './EquipmentThumb'

interface PhotoViewerProps { photos: Photo[]; index: number; name: string; onMove: (index: number) => void; onClose: () => void }

/** Große Ansicht zum Blättern, auch mit den Pfeiltasten. */
export function PhotoViewer({ photos, index, name, onMove, onClose }: PhotoViewerProps) {
  const dialog = useRef<HTMLDialogElement>(null)
  useEffect(() => { const node = dialog.current; node?.showModal(); return () => node?.close() }, [])
  const { url, error, retry } = usePhoto(photos[index]?.id, 'large')
  const step = (by: number) => { if (photos[index + by]) onMove(index + by) }
  const title = `${name}, Foto ${index + 1} von ${photos.length}`
  return (
    <dialog ref={dialog} className="photo-viewer" aria-label={title} onCancel={onClose} onClick={event => { if (event.target === dialog.current) onClose() }}
      onKeyDown={event => {
        event.stopPropagation()
        if (event.key === 'ArrowLeft') step(-1)
        if (event.key === 'ArrowRight') step(1)
      }}>
      <header><span>{title}</span><button type="button" autoFocus aria-label="Foto schließen" onClick={onClose}><X /></button></header>
      <div className="photo-viewer__stage">
        {photos.length > 1 && <button type="button" aria-label="Voriges Foto" disabled={index === 0} onClick={() => step(-1)}><ChevronLeft /></button>}
        {url ? <img src={url} alt={title} /> : error ? <p role="alert">Das Foto konnte nicht geladen werden. <button type="button" onClick={retry}>Erneut versuchen</button></p> : <p role="status">Foto wird geladen…</p>}
        {photos.length > 1 && <button type="button" aria-label="Nächstes Foto" disabled={index === photos.length - 1} onClick={() => step(1)}><ChevronRight /></button>}
      </div>
    </dialog>
  )
}
