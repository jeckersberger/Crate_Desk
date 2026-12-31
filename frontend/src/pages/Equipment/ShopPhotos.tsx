import { useMutation, useQueryClient } from '@tanstack/react-query'
import { PhotoImage, usePhotos } from '../../components/Photos/PhotoGallery'
import { wireError } from '../../services/moduleWire'
import { photoApi, photoKey, type PhotoOwner } from '../../services/photos'

/** Wählt aus, welche Fotos eines Geräts oder Gerätetyps der Webshop zeigen darf. Jeder Klick gilt sofort. */
export function ShopPhotos({ owner = 'equipment', id, visible }: { owner?: PhotoOwner; id: string; visible: boolean }) {
  const client = useQueryClient()
  const list = usePhotos(owner, id)
  const change = useMutation({
    mutationFn: ({ id, show }: { id: string; show: boolean }) => photoApi.showInShop(id, show),
    onSettled: () => client.invalidateQueries({ queryKey: [...photoKey, 'list'] }),
  })
  if (list.isLoading) return <p role="status">Fotos werden geladen…</p>
  if (list.error) return <p role="alert">Die Fotos konnten nicht geladen werden. {wireError(list.error)}</p>
  if (!list.data?.length) return <p>Noch keine Fotos. Fotos fügen Sie {owner === 'equipment' ? 'in der Geräteansicht' : 'beim Gerätetyp'} hinzu.</p>
  return (
    <div role="group" aria-label="Fotos im Webshop">
      <p>Diese Fotos zeigt der Webshop, in dieser Reihenfolge. Die Auswahl wird sofort gespeichert.</p>
      {visible && !list.data.some(photo => photo.shop_visible) && <p role="status">Noch ist kein Foto für den Webshop ausgewählt.</p>}
      {change.error && <p role="alert">{wireError(change.error)}</p>}
      <ul className="shop-photos">
        {list.data.map((photo, index) => <li key={photo.id}><label>
          <PhotoImage id={photo.id} alt={`Foto ${index + 1}`} />
          <span><input type="checkbox" checked={change.isPending && change.variables.id === photo.id ? change.variables.show : photo.shop_visible} disabled={change.isPending} onChange={event => change.mutate({ id: photo.id, show: event.target.checked })} /> Im Webshop</span>
        </label></li>)}
      </ul>
    </div>
  )
}
