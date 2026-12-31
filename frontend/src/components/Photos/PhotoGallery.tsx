import { useState, type DragEvent } from 'react'
import { createPortal } from 'react-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, ArrowRight, Camera, ImagePlus, Images, Star, Trash2 } from 'lucide-react'
import { apiErrorMessage } from '../../services/apiError'
import { MAX_PHOTOS, PHOTO_TYPES, photoApi, photoKey, photoProblem, type Photo, type PhotoOwner } from '../../services/photos'
import { usePermissions } from '../../services/roles'
import { useAuthStore } from '../../stores/authStore'
import { ConfirmationDialog } from '../Modal/Modal'
import { usePhoto } from './EquipmentThumb'
import { PhotoViewer } from './PhotoViewer'
import './Photos.scss'

export function usePhotos(owner: PhotoOwner, id: string) {
  const tenant = useAuthStore(state => state.tenantId)
  return useQuery({ queryKey: [...photoKey, 'list', tenant, owner, id], queryFn: () => photoApi.list(owner, id), staleTime: 0 })
}

export function PhotoImage({ id, alt }: { id: string; alt: string }) {
  const { url, error, retry } = usePhoto(id, 'thumbnail')
  if (error) return <button type="button" className="photo-gallery__failed" onClick={retry}>Erneut laden</button>
  return url ? <img src={url} alt={alt} /> : <span className="photo-gallery__loading" aria-label="Foto wird geladen" />
}

interface PhotoGalleryProps { owner: PhotoOwner; id: string; name: string; hint?: string }

/** Fotos eines Geräts oder Gerätetyps: ansehen, hinzufügen, ordnen und löschen. */
export function PhotoGallery({ owner, id, name, hint }: PhotoGalleryProps) {
  const { write, manage } = usePermissions()
  const client = useQueryClient()
  const list = usePhotos(owner, id)
  const photos = list.data ?? []
  const [open, setOpen] = useState<number | null>(null)
  const [deleting, setDeleting] = useState<Photo | null>(null)
  const [dragging, setDragging] = useState(false)
  const [progress, setProgress] = useState('')
  const refresh = () => client.invalidateQueries({ queryKey: photoKey, predicate: query => query.queryKey[1] !== 'image' })

  const upload = useMutation({
    mutationFn: async (files: File[]) => {
      const problems: string[] = []
      for (const [index, file] of files.entries()) {
        setProgress(files.length > 1 ? `Foto ${index + 1} von ${files.length} wird gespeichert…` : 'Foto wird gespeichert…')
        const problem = photoProblem(file) || await photoApi.upload(owner, id, file).then(() => '', (error: unknown) => apiErrorMessage(error, 'Das Foto konnte nicht gespeichert werden.'))
        if (problem) problems.push(`${file.name}: ${problem}`)
      }
      return problems
    },
    onSettled: () => { setProgress(''); return refresh() },
  })
  const change = useMutation({ mutationFn: (work: () => Promise<unknown>) => work(), onSettled: refresh })
  const busy = upload.isPending || change.isPending
  const add = (files: FileList | null) => { if (files?.length && !busy) upload.mutate([...files]) }
  const move = (from: number, to: number) => {
    const ids = photos.map(photo => photo.id)
    ids.splice(to, 0, ...ids.splice(from, 1))
    change.mutate(() => photoApi.reorder(owner, id, ids))
  }
  const drag = (event: DragEvent, active: boolean) => {
    if (!write || !event.dataTransfer.types.includes('Files')) return
    event.preventDefault()
    setDragging(active)
  }
  const picker = (label: string, icon: JSX.Element, camera = false) => (
    <label className={`btn btn--secondary btn--sm${busy ? ' is-busy' : ''}${camera ? ' photo-gallery__camera' : ''}`}>
      {icon} {label}
      <input type="file" accept={PHOTO_TYPES.join(',')} multiple={!camera} capture={camera ? 'environment' : undefined} disabled={busy}
        onChange={event => { add(event.target.files); event.target.value = '' }} />
    </label>
  )

  return (
    <section className={`detail-card photo-gallery${dragging ? ' is-dragging' : ''}`} aria-label="Fotos"
      onDragOver={event => drag(event, true)} onDragLeave={event => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setDragging(false) }}
      onDrop={event => { drag(event, false); if (write) add(event.dataTransfer.files) }}>
      <header>
        <h2><Images size={18} aria-hidden /> Fotos{photos.length ? ` (${photos.length})` : ''}</h2>
        {write && photos.length < MAX_PHOTOS && <div className="photo-gallery__add">
          {picker('Foto aufnehmen', <Camera size={14} aria-hidden />, true)}
          {picker('Fotos hinzufügen', <ImagePlus size={14} aria-hidden />)}
        </div>}
      </header>
      {hint && <p className="photo-gallery__hint">{hint}</p>}
      {progress && <p role="status">{progress}</p>}
      {!!upload.data?.length && <ul className="photo-gallery__problems" role="alert">{upload.data.map(problem => <li key={problem}>{problem}</li>)}</ul>}
      {change.error && <p role="alert" className="photo-gallery__problems">{apiErrorMessage(change.error, 'Die Änderung konnte nicht gespeichert werden.')}</p>}
      {list.isLoading ? <p role="status">Fotos werden geladen…</p>
        : list.error ? <p role="alert" className="photo-gallery__problems">Die Fotos konnten nicht geladen werden. <button type="button" className="btn btn--secondary btn--sm" onClick={() => void list.refetch()}>Erneut laden</button></p>
          : !photos.length ? <p className="photo-gallery__hint">{write ? 'Noch keine Fotos. Wählen Sie Bilder aus oder ziehen Sie sie hierher. Das erste Foto wird das Titelbild.' : 'Noch keine Fotos.'}</p>
            : <ul className="photo-gallery__list">
              {photos.map((photo, index) => (
                <li key={photo.id}>
                  <button type="button" className="photo-gallery__open" aria-label={`Foto ${index + 1} groß anzeigen`} onClick={() => setOpen(index)}><PhotoImage id={photo.id} alt={`${name}, Foto ${index + 1}`} /></button>
                  {index === 0 && <span className="photo-gallery__cover">Titelbild</span>}
                  {manage && <div className="photo-gallery__tools">
                    <button type="button" title="Nach vorn" aria-label={`Foto ${index + 1} nach vorn`} disabled={busy || index === 0} onClick={() => move(index, index - 1)}><ArrowLeft size={16} /></button>
                    <button type="button" title="Nach hinten" aria-label={`Foto ${index + 1} nach hinten`} disabled={busy || index === photos.length - 1} onClick={() => move(index, index + 1)}><ArrowRight size={16} /></button>
                    <button type="button" title="Als Titelbild verwenden" aria-label={`Foto ${index + 1} als Titelbild verwenden`} disabled={busy || index === 0} onClick={() => move(index, 0)}><Star size={16} /></button>
                    <button type="button" title="Löschen" aria-label={`Foto ${index + 1} löschen`} disabled={busy} onClick={() => setDeleting(photo)}><Trash2 size={16} /></button>
                  </div>}
                </li>
              ))}
            </ul>}
      {open !== null && photos[open] && <PhotoViewer photos={photos} index={open} name={name} onMove={setOpen} onClose={() => setOpen(null)} />}
      {createPortal(<ConfirmationDialog isOpen={!!deleting} title="Foto löschen?" danger busy={change.isPending} confirmLabel="Endgültig löschen" onClose={() => setDeleting(null)}
        onConfirm={() => { if (deleting) change.mutate(() => photoApi.remove(deleting.id), { onSettled: () => setDeleting(null) }) }}>
        <p>Das Foto wird für alle Benutzer gelöscht und lässt sich nicht wiederherstellen.</p>
      </ConfirmationDialog>, document.body)}
    </section>
  )
}
