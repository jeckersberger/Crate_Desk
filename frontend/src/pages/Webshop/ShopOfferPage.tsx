import { useEffect, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { EquipmentThumb } from '../../components/Photos/EquipmentThumb'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { Modal } from '../../components/Modal/Modal'
import { counted, formatMoney } from '../../services/finance'
import { wireError } from '../../services/moduleWire'
import type { ShopRef } from '../../services/shop'
import { OFFER_KINDS, OFFER_PAGE, shopStaffApi, shopStaffKey, type OfferItem } from '../../services/shopStaff'
import { ShopPhotos } from '../Equipment/ShopPhotos'
import { Loaded, Pager } from '../Invoices/financeViews'
import '../Equipment/Equipment.scss'

const refKey = (item: ShopRef) => `${item.kind}:${item.id}`

function EditDialog({ item, onClose }: { item: OfferItem; onClose: () => void }) {
  const client = useQueryClient(), [text, setText] = useState(item.description)
  const close = () => { void client.invalidateQueries({ queryKey: shopStaffKey }); onClose() }
  const save = useMutation({ mutationFn: () => shopStaffApi.changeOffer([item], { description: text }), onSuccess: close })
  return (
    <Modal isOpen onClose={save.isPending ? () => undefined : close} title={`${item.name} im Shop`} footer={<>
      <button type="button" className="btn btn--secondary" disabled={save.isPending} onClick={close}>Abbrechen</button>
      <button type="button" className="btn btn--primary" disabled={save.isPending} onClick={() => save.mutate()}>{save.isPending ? 'Wird gespeichert…' : 'Text speichern'}</button>
    </>}>
      <TextArea label="Text für den Webshop" rows={6} maxLength={5000} value={text} onChange={event => setText(event.target.value)} placeholder="Leer lassen: Es erscheint nur der Name." />
      {save.error && <p role="alert">{wireError(save.error)}</p>}
      {item.kind === 'set' ? <p className="module-hint">Ein Set zeigt die freigegebenen Fotos seiner Gerätetypen.</p>
        : <ShopPhotos owner={item.kind === 'type' ? 'equipment_type' : 'equipment'} id={item.id} visible={item.visible} />}
    </Modal>
  )
}

export default function ShopOfferPage() {
  const client = useQueryClient()
  const [text, setText] = useState(''), [filter, setFilter] = useState({ search: '', kind: '', visible: '', page: 1 })
  const [chosen, setChosen] = useState<string[]>([]), [editing, setEditing] = useState<OfferItem | null>(null)
  useEffect(() => { const timer = setTimeout(() => setFilter(current => current.search === text.trim() ? current : { ...current, search: text.trim(), page: 1 }), 300); return () => clearTimeout(timer) }, [text])
  // Ausgewählt ist nur, was man gerade sieht.
  useEffect(() => setChosen([]), [filter])
  const offer = useQuery({ queryKey: [...shopStaffKey, 'offer', filter], queryFn: () => shopStaffApi.offer(filter), placeholderData: keepPreviousData, staleTime: 15_000 })
  const items = offer.data?.items ?? [], picked = items.filter(item => chosen.includes(refKey(item)))
  const photos = useQuery({ queryKey: [...shopStaffKey, 'photos', items.map(refKey)], queryFn: () => shopStaffApi.photoCounts(items), enabled: items.length > 0, staleTime: 15_000 })
  const change = useMutation({
    mutationFn: ({ items, visible }: { items: ShopRef[]; visible: boolean }) => shopStaffApi.changeOffer(items, { visible }),
    onSuccess: () => setChosen([]), onSettled: () => client.invalidateQueries({ queryKey: shopStaffKey }),
  })
  const photoText = (item: OfferItem) => { const count = photos.data?.get(item.id); return count === undefined ? '…' : count ? counted(count, 'Foto', 'Fotos') : 'kein Foto' }
  return <>
    <p className="module-hint">Einzeln geführte Geräte desselben Gerätetyps erscheinen im Shop als ein Artikel. Geräte ohne Typ und Sets stehen für sich.</p>
    <section className="module-filters" aria-label="Filter">
      <Input label="Suche" type="search" maxLength={100} value={text} onChange={event => setText(event.target.value)} />
      <Select label="Art" placeholder="Alles" options={Object.entries(OFFER_KINDS).map(([value, label]) => ({ value, label }))} value={filter.kind} onChange={event => setFilter({ ...filter, kind: event.target.value, page: 1 })} />
      <Select label="Im Shop" placeholder="Alle" options={[{ value: 'true', label: 'Steht im Shop' }, { value: 'false', label: 'Steht nicht im Shop' }]} value={filter.visible} onChange={event => setFilter({ ...filter, visible: event.target.value, page: 1 })} />
    </section>
    {change.error && <p className="module-alert" role="alert">{wireError(change.error)}</p>}
    <Loaded query={offer} failed="Die Übersicht konnte nicht geladen werden">
      {data => data.items.length === 0 ? <p className="module-hint">{filter.search || filter.kind || filter.visible ? 'Nichts für diese Auswahl gefunden.' : 'Noch gibt es keine Geräte, die sich anbieten lassen.'}</p> : <>
        <div className="module-actions webshop-bulk">
          <label className="webshop-all"><input type="checkbox" checked={picked.length === items.length} onChange={event => setChosen(event.target.checked ? items.map(refKey) : [])} /> Alle auf dieser Seite</label>
          <span className="module-hint" role="status">{counted(picked.length, 'ausgewählt', 'ausgewählt')}</span>
          <button type="button" className="btn btn--primary btn--sm" disabled={!picked.length || change.isPending} onClick={() => change.mutate({ items: picked, visible: true })}>In den Shop stellen</button>
          <button type="button" className="btn btn--secondary btn--sm" disabled={!picked.length || change.isPending} onClick={() => change.mutate({ items: picked, visible: false })}>Aus dem Shop nehmen</button>
        </div>
        <ul className="webshop-offer" aria-busy={offer.isPlaceholderData}>{data.items.map(item => {
          const key = refKey(item)
          return <li key={key}>
            <input type="checkbox" aria-label={`${item.name} auswählen`} checked={chosen.includes(key)} onChange={event => setChosen(event.target.checked ? [...chosen, key] : chosen.filter(entry => entry !== key))} />
            <EquipmentThumb equipmentId={item.kind === 'device' ? item.id : undefined} typeId={item.photo_type_ids[0]} />
            <div><strong>{item.name}</strong><small>{[OFFER_KINDS[item.kind], item.category, item.day_price_net === null ? 'ohne Preis' : `${formatMoney(item.day_price_net)} netto am Tag`].filter(Boolean).join(' · ')}</small>
              <small>{photoText(item)} · {item.description ? 'mit Text' : 'kein Text'}</small></div>
            <button type="button" className="btn btn--secondary btn--sm" aria-label={`Text und Fotos von ${item.name}`} onClick={() => setEditing(item)}>Text und Fotos</button>
            <label className="webshop-switch"><input type="checkbox" role="switch" aria-label={`${item.name} im Shop zeigen`} checked={change.isPending && change.variables.items.some(entry => refKey(entry) === key) ? change.variables.visible : item.visible} disabled={change.isPending} onChange={event => change.mutate({ items: [item], visible: event.target.checked })} /> Im Shop</label>
          </li>
        })}</ul>
        <Pager page={filter.page} perPage={OFFER_PAGE} total={data.total} onChange={page => setFilter({ ...filter, page })} />
      </>}
    </Loaded>
    {editing && <EditDialog item={editing} onClose={() => setEditing(null)} />}
  </>
}
