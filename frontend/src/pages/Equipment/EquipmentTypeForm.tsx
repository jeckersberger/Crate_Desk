import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { categoryApi, equipmentTypeApi } from '../../services/api'
import { equipmentMasterdata } from '../../services/equipmentMasterdata'
import { rentalError } from '../../services/projectRental'
import type { Category, EquipmentType, EquipmentTypeInput } from '../../types/equipment'
import { PhotoGallery } from '../../components/Photos/PhotoGallery'
import { Modal } from '../../components/Modal/Modal'
import { ChevronDown, ChevronUp } from 'lucide-react'
import './EquipmentTypes.scss'
import './EquipmentMasterdata.scss'
import { MasterdataPendingNotice } from './MasterdataPendingNotice'
import { useAuthStore } from '../../stores/authStore'

interface Props {
  type: EquipmentType | null
  onClose: () => void
  onSuccess: (result: { typeId: string; name: string; itemIds: string[] }) => void
}

const decimal = (value: string) => value.trim().replace(',', '.')

function EquipmentTypeForm({ type, onClose, onSuccess }: Props) {
  const isEdit = !!type
  const sessionId = useAuthStore(state => state.sessionId)
  const [name, setName] = useState('')
  const [count, setCount] = useState(1)
  const [advanced, setAdvanced] = useState(false)
  const [categoryId, setCategoryId] = useState('')
  const [description, setDescription] = useState('')
  const [manufacturer, setManufacturer] = useState('')
  const [model, setModel] = useState('')
  const [skuPrefix, setSkuPrefix] = useState('')
  const [dayPrice, setDayPrice] = useState('0')
  const [weekPrice, setWeekPrice] = useState('0')
  const [replacementValue, setReplacementValue] = useState('0')
  const [weight, setWeight] = useState('')
  const [length, setLength] = useState('')
  const [width, setWidth] = useState('')
  const [height, setHeight] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [confirmed, setConfirmed] = useState<{ typeId: string; name: string; itemIds: string[] } | null>(null)

  const { data: categories = [] } = useQuery({
    queryKey: ['categories', sessionId], queryFn: () => categoryApi.list() as Promise<Category[]>, staleTime: 600_000,
  })

  useEffect(() => {
    if (!type) return
    setName(type.name)
    setCategoryId(type.category_id || '')
    setDescription(type.description || '')
    setManufacturer(type.manufacturer || '')
    setModel(type.model || '')
    setSkuPrefix(type.sku_prefix || '')
    setDayPrice(String(type.rental_price_day ?? 0))
    setWeekPrice(String(type.rental_price_week ?? 0))
    setReplacementValue(String(type.replacement_value ?? 0))
    setWeight(type.weight == null ? '' : String(type.weight))
    setLength(type.dimensions?.length == null ? '' : String(type.dimensions.length))
    setWidth(type.dimensions?.width == null ? '' : String(type.dimensions.width))
    setHeight(type.dimensions?.height == null ? '' : String(type.dimensions.height))
    setAdvanced(true)
  }, [type])

  const validCount = Number.isSafeInteger(count) && count >= 0 && count <= 500
  const canSubmit = !!name.trim() && validCount && !busy && !confirmed && !equipmentMasterdata.pending()

  async function refreshConfirmed(result: { typeId: string; name: string; itemIds: string[] }) {
    await equipmentTypeApi.getById(result.typeId)
    onSuccess(result)
  }

  async function save() {
    if (!canSubmit) return
    setBusy(true); setError('')
    try {
      const input: EquipmentTypeInput = {
        name: name.trim(), category_id: categoryId || null, description: description.trim(),
        rental_price_day: decimal(dayPrice), rental_price_week: decimal(weekPrice), replacement_value: decimal(replacementValue),
        manufacturer: manufacturer.trim(), model: model.trim(), sku_prefix: skuPrefix.trim(),
        weight: decimal(weight) || null,
        dimensions: { length: decimal(length) || null, width: decimal(width) || null, height: decimal(height) || null, unit: 'cm' },
      }
      if (type) {
        const receipt = await equipmentMasterdata.updateType(type.id, type.updated_at, input)
        const result = { typeId: receipt.after.id, name: receipt.after.name, itemIds: [] }
        setConfirmed(result)
        await refreshConfirmed(result)
      } else {
        const receipt = await equipmentMasterdata.createType(input, count > 0 ? { count, name_prefix: input.name } : undefined)
        const result = { typeId: receipt.equipment_type.id, name: receipt.equipment_type.name, itemIds: receipt.items.map(item => item.id) }
        setConfirmed(result)
        if (receipt.items.length !== count || receipt.items.some(item => !item.barcode)) {
          throw new Error('Die erstellten Einzelartikel konnten nicht vollständig mit Barcodes bestätigt werden. Bitte den Typ neu laden.')
        }
        await refreshConfirmed(result)
      }
    } catch (failure) { setError(rentalError(failure)) }
    finally { setBusy(false) }
  }

  return <Modal isOpen onClose={busy ? () => undefined : onClose} title={isEdit ? 'Equipment-Typ bearbeiten' : 'Neuer Equipment-Typ'} size="md">
    <div className="et-quick-form masterdata-type-form">
      {error && <p role="alert" className="error-message">{error}</p>}
      <MasterdataPendingNotice onResolved={async receipt => {
        if (receipt.kind !== 'type_create' && receipt.kind !== 'type_update') throw new Error('Ein anderer Stammdatenvorgang wurde bestätigt.')
        const result = receipt.kind === 'type_create'
          ? { typeId: receipt.equipment_type.id, name: receipt.equipment_type.name, itemIds: receipt.items.map(item => item.id) }
          : { typeId: receipt.after.id, name: receipt.after.name, itemIds: [] }
        setConfirmed(result)
        await refreshConfirmed(result)
      }} />
      {confirmed && <div role="status">
        <p>Typ gespeichert. {confirmed.itemIds.length} Einzelartikel wurden angelegt. Der aktuelle Stand muss noch geladen werden.</p>
        <button type="button" className="btn btn--secondary" disabled={busy} onClick={() => void refreshConfirmed(confirmed).catch(failure => setError(rentalError(failure)))}>Aktuellen Typ laden</button>
      </div>}
      <div className="et-quick-form__main">
        <label className="et-quick-form__label" htmlFor="type-name">Typname *</label>
        <input id="type-name" className="et-quick-form__input" value={name} onChange={event => setName(event.target.value)} placeholder="z.B. QSC K12.2" autoFocus />
        {!isEdit && <div>
          <label className="et-quick-form__label" htmlFor="type-count">Anzahl Einzelartikel</label>
          <input id="type-count" className="et-quick-form__input et-quick-form__input--small" type="number" min={0} max={500} step={1}
            value={count} onChange={event => setCount(Number(event.target.value))} />
          <span className="et-quick-form__hint">Jeder Einzelartikel erhält Menge 1 und einen gespeicherten Barcode. Bei 0 wird nur der Typ angelegt.</span>
          {!validCount && <p role="alert">Bitte eine ganze Anzahl zwischen 0 und 500 eingeben.</p>}
        </div>}
      </div>
      <button type="button" className="et-quick-form__expand" onClick={() => setAdvanced(!advanced)}>
        {advanced ? <ChevronUp size={16} /> : <ChevronDown size={16} />}{advanced ? 'Weniger Details' : 'Mehr Details'}
      </button>
      {advanced && <div className="et-quick-form__advanced">
        <div className="et-quick-form__grid">
          <div><label className="et-quick-form__label" htmlFor="type-category">Kategorie</label>
            <select id="type-category" className="et-quick-form__input" value={categoryId} onChange={event => setCategoryId(event.target.value)}>
              <option value="">Keine Kategorie</option>{categories.map(category => <option key={category.id} value={category.id}>{category.name}</option>)}
            </select></div>
          <div><label className="et-quick-form__label" htmlFor="type-manufacturer">Hersteller</label><input id="type-manufacturer" className="et-quick-form__input" value={manufacturer} onChange={event => setManufacturer(event.target.value)} /></div>
          <div><label className="et-quick-form__label" htmlFor="type-model">Modell</label><input id="type-model" className="et-quick-form__input" value={model} onChange={event => setModel(event.target.value)} /></div>
          <div><label className="et-quick-form__label" htmlFor="type-sku-prefix">SKU-Präfix</label><input id="type-sku-prefix" className="et-quick-form__input" value={skuPrefix} onChange={event => setSkuPrefix(event.target.value)} /></div>
          <div><label className="et-quick-form__label" htmlFor="type-day-price">Tagespreis (€)</label><input id="type-day-price" className="et-quick-form__input" inputMode="decimal" value={dayPrice} onChange={event => setDayPrice(event.target.value)} /></div>
          <div><label className="et-quick-form__label" htmlFor="type-week-price">Wochenpreis (€)</label><input id="type-week-price" className="et-quick-form__input" inputMode="decimal" value={weekPrice} onChange={event => setWeekPrice(event.target.value)} /></div>
          <div><label className="et-quick-form__label" htmlFor="type-replacement">Ersatzwert (€)</label><input id="type-replacement" className="et-quick-form__input" inputMode="decimal" value={replacementValue} onChange={event => setReplacementValue(event.target.value)} /></div>
          <div><label className="et-quick-form__label" htmlFor="type-weight">Gewicht (kg)</label><input id="type-weight" className="et-quick-form__input" inputMode="decimal" value={weight} onChange={event => setWeight(event.target.value)} /></div>
          <div><label className="et-quick-form__label" htmlFor="type-length">Tiefe/Länge (cm)</label><input id="type-length" className="et-quick-form__input" inputMode="decimal" value={length} onChange={event => setLength(event.target.value)} /></div>
          <div><label className="et-quick-form__label" htmlFor="type-width">Breite (cm)</label><input id="type-width" className="et-quick-form__input" inputMode="decimal" value={width} onChange={event => setWidth(event.target.value)} /></div>
          <div><label className="et-quick-form__label" htmlFor="type-height">Höhe (cm)</label><input id="type-height" className="et-quick-form__input" inputMode="decimal" value={height} onChange={event => setHeight(event.target.value)} /></div>
        </div>
        <div><label className="et-quick-form__label" htmlFor="type-description">Beschreibung</label><textarea id="type-description" className="et-quick-form__input" value={description} onChange={event => setDescription(event.target.value)} rows={3} /></div>
      </div>}
      {type && <PhotoGallery owner="equipment_type" id={type.id} name={type.name} hint="Geräte dieses Typs ohne eigenes Foto zeigen das Titelbild des Typs. Fotos werden sofort gespeichert." />}
      <div className="et-quick-form__actions">
        <button type="button" className="btn btn--secondary" onClick={onClose} disabled={busy}>Abbrechen</button>
        <button type="button" className="btn btn--primary" disabled={!canSubmit} onClick={() => void save()}>
          {busy ? 'Wird gespeichert…' : isEdit ? 'Speichern' : `Erstellen${count > 0 ? ` (${count} Artikel)` : ''}`}
        </button>
      </div>
    </div>
  </Modal>
}

export default EquipmentTypeForm
