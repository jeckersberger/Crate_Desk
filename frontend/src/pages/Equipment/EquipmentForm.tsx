import { useEffect, useRef, useState } from 'react'
import { useNavigate, useParams, Link } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { categoryApi, equipmentApi } from '../../services/api'
import { equipmentMasterdata } from '../../services/equipmentMasterdata'
import { rentalError } from '../../services/projectRental'
import type { ArticleKind, Category, Equipment, EquipmentInput, EquipmentMetadataInput } from '../../types/equipment'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { MasterdataPendingNotice } from './MasterdataPendingNotice'
import { loadEquipmentTypes } from './loadEquipmentTypes'
import { useAuthStore } from '../../stores/authStore'
import { kindLabels, minimumFromInput } from '../../services/stockList'
import { ShopPhotos } from './ShopPhotos'
import { useModuleVisible } from '../../stores/moduleStore'
import { IndustryFields } from './IndustryFields'
import { useIndustry } from '../../services/industry'
import { ExtraFieldsEditor } from './ExtraFieldsEditor'
import { extraFields, mergeExtraFields, type ExtraField } from './extraFields'
import './Equipment.scss'
import './EquipmentMasterdata.scss'

type Field = 'name' | 'quantity' | 'category' | 'type' | 'sku' | 'barcode' | 'serial' | 'description' |
  'manufacturer' | 'model' | 'notes' | 'day' | 'week' | 'replacement' | 'purchase' |
  'weight' | 'length' | 'width' | 'height' | 'purchaseDate' | 'unit' | 'minimum' | 'shopText'
type Draft = Record<Field, string> & { kind: ArticleKind; shop: boolean }
const units = ['Stück', 'Meter', 'Rolle', 'Liter', 'Packung', 'Karton', 'Kilogramm']
const blank: Draft = {
  name: '', quantity: '1', category: '', type: '', sku: '', barcode: '', serial: '', description: '',
  manufacturer: '', model: '', notes: '', day: '0', week: '0', replacement: '0', purchase: '0',
  weight: '', length: '', width: '', height: '', purchaseDate: '',
  kind: 'device', unit: 'Stück', minimum: '', shop: false, shopText: '',
}
const decimal = (value: string) => value.trim().replace(',', '.')
function fromEquipment(item: Equipment): Draft {
  return {
    name: item.name, quantity: String(item.quantity_total ?? 1), category: item.category_id || '',
    type: item.equipment_type_id || '', sku: item.sku || '', barcode: item.barcode || '',
    serial: item.serial_number || '', description: item.description || '', manufacturer: item.manufacturer || '',
    model: item.model || '', notes: item.notes || '', day: String(item.rental_price_day ?? 0),
    week: String(item.rental_price_week ?? 0), replacement: String(item.replacement_value ?? 0),
    purchase: String(item.purchase_price ?? 0), weight: item.weight == null ? '' : String(item.weight),
    length: item.dimensions?.length == null ? '' : String(item.dimensions.length),
    width: item.dimensions?.width == null ? '' : String(item.dimensions.width),
    height: item.dimensions?.height == null ? '' : String(item.dimensions.height),
    purchaseDate: item.purchase_date?.slice(0, 10) || '',
    kind: item.kind ?? 'device', unit: item.unit || 'Stück', minimum: item.minimum_stock ? String(item.minimum_stock) : '',
    shop: item.shop_visible ?? false, shopText: item.shop_description || '',
  }
}
function inputFromDraft(draft: Draft, customFields: Record<string, unknown> | null, webshop: boolean): EquipmentMetadataInput {
  return {
    name: draft.name.trim(), kind: draft.kind, unit: draft.unit.trim() || 'Stück', minimum_stock: minimumFromInput(draft.minimum), category_id: draft.category || null, equipment_type_id: draft.type || null,
    sku: draft.sku.trim() || null, barcode: draft.barcode.trim(), serial_number: draft.serial.trim() || null,
    description: draft.description.trim() || null, manufacturer: draft.manufacturer.trim() || null,
    model: draft.model.trim() || null, notes: draft.notes.trim() || null,
    rental_price_day: decimal(draft.day || '0'), rental_price_week: decimal(draft.week || '0'),
    replacement_value: decimal(draft.replacement || '0'), purchase_price: decimal(draft.purchase || '0'),
    weight: draft.weight.trim() ? decimal(draft.weight) : null,
    dimensions: {
      length: draft.length.trim() ? decimal(draft.length) : null,
      width: draft.width.trim() ? decimal(draft.width) : null,
      height: draft.height.trim() ? decimal(draft.height) : null, unit: 'cm',
    },
    purchase_date: draft.purchaseDate || null, custom_fields: customFields,
    ...(webshop ? { shop_visible: draft.shop, shop_description: draft.shopText.trim() || null } : {}),
  }
}

function EquipmentFormSession({ sessionId }: { sessionId: string }) {
  const { id } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const webshop = useModuleVisible()('webshop')
  const ownNames = useIndustry().fields.map(field => field.name)
  const loadedId = useRef<string | null>(null)
  const [draft, setDraft] = useState<Draft>(blank)
  const [expectedUpdatedAt, setExpectedUpdatedAt] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [extra, setExtra] = useState<ExtraField[]>([])
  const problem = useRef<HTMLParagraphElement>(null)
  const [savedId, setSavedId] = useState('')
  const [savedBarcode, setSavedBarcode] = useState('')
  const { data: equipment, isLoading: loadingEquipment } = useQuery({
    queryKey: ['equipment', sessionId, id], queryFn: () => equipmentApi.getById(id!), enabled: !!id,
  })
  const { data: categories = [] } = useQuery({ queryKey: ['categories', sessionId], queryFn: () => categoryApi.list() as Promise<Category[]> })
  const { data: types = [] } = useQuery({ queryKey: ['equipment-types', sessionId, 'form'], queryFn: loadEquipmentTypes })

  useEffect(() => {
    if (id && equipment && loadedId.current !== id) {
      setDraft(fromEquipment(equipment))
      setExtra(extraFields(equipment.custom_fields))
      setExpectedUpdatedAt(equipment.updated_at)
      loadedId.current = id
    }
  }, [equipment, id])

  // Der Knopf zum Speichern steht unten, die Meldung oben.
  useEffect(() => { if (error) { problem.current?.scrollIntoView({ block: 'center' }); problem.current?.focus() } }, [error])

  function field(key: Field, value: string) { setDraft(current => ({ ...current, [key]: value })) }
  function control(key: Field, label: string, hint?: string) {
    return <Input key={key} label={label} value={draft[key]} onChange={event => field(key, event.target.value)} placeholder={hint} />
  }
  async function refreshCurrent(equipmentId: string) {
    const current = await equipmentApi.getById(equipmentId)
    await queryClient.invalidateQueries({ queryKey: ['equipment-list'] })
    await queryClient.invalidateQueries({ queryKey: ['equipment-types'] })
    setSavedBarcode(current.barcode || '')
    setError('')
    return current
  }
  async function save(event: React.FormEvent) {
    event.preventDefault()
    if (busy || savedId || equipmentMasterdata.pending()) return
    setBusy(true); setError('')
    try {
      const changes = inputFromDraft(draft, mergeExtraFields(extra, equipment?.custom_fields), webshop)
      if (!changes.name) throw new Error('Name ist erforderlich.')
      let equipmentId: string
      if (id) {
        if (!expectedUpdatedAt) throw new Error('Der Änderungsstand fehlt. Gerät erneut laden.')
        const receipt = await equipmentMasterdata.updateEquipmentMetadata(id, expectedUpdatedAt, changes)
        equipmentId = receipt.after.id
      } else {
        const count = Number(draft.quantity)
        const least = draft.kind === 'consumable' ? 0 : 1
        if (!draft.quantity.trim() || !Number.isSafeInteger(count) || count < least) throw new Error(`Gesamtmenge muss eine ganze Zahl ab ${least} sein.`)
        const receipt = await equipmentMasterdata.createEquipment({ ...changes, name: changes.name, quantity_total: count } as EquipmentInput)
        equipmentId = receipt.equipment.id
      }
      // Acknowledgement proves the write, while GET proves the current state.
      setSavedId(equipmentId)
      await refreshCurrent(equipmentId)
    } catch (failure) { setError(rentalError(failure)) }
    finally { setBusy(false) }
  }

  if (id && loadingEquipment) return <div className="equipment-form-page masterdata-page"><p>Gerät wird geladen…</p></div>
  if (id && !equipment) return <div className="equipment-form-page masterdata-page"><p role="alert">Gerät konnte nicht geladen werden.</p></div>
  return <div className="equipment-form-page masterdata-page">
    <div className="page-header"><div>
      <h1 className="page-title">{id ? 'Gerät bearbeiten' : 'Neues Gerät'}</h1>
      <p className="page-subtitle">{id ? 'Stammdaten ändern.' : 'Name und Menge genügen. Alles andere lässt sich später ergänzen, der Barcode entsteht automatisch.'}</p>
    </div></div>
    <MasterdataPendingNotice onResolved={async receipt => {
      if (receipt.kind === 'equipment_create') setSavedId(receipt.equipment.id)
      else if (receipt.kind === 'equipment_update') setSavedId(receipt.after.id)
      if (receipt.kind === 'equipment_create' || receipt.kind === 'equipment_update') await refreshCurrent(receipt.kind === 'equipment_create' ? receipt.equipment.id : receipt.after.id)
    }} />
    {error && <p ref={problem} tabIndex={-1} className="error-message" role="alert">{error}</p>}
    {savedId ? <div className="form-section" role="status">
      <h2>Gerät gespeichert</h2><p>Gespeicherter Barcode: <strong>{savedBarcode || 'Aktuelle Daten noch nicht geladen'}</strong></p>
      {!savedBarcode && <button type="button" className="btn btn--secondary" onClick={() => void refreshCurrent(savedId).catch(failure => setError(rentalError(failure)))}>Aktuellen Stand laden</button>}
      <Link className="btn btn--primary" to={`/equipment/${savedId}`}>Geräteansicht öffnen</Link>
      {savedBarcode && <Link className="btn btn--secondary" to="/equipment/labels">Label drucken</Link>}
    </div> : <form className="form-section" onSubmit={event => void save(event)}>
      <h2 className="form-section__title">Gerät und Zuordnung</h2>
      <div className="form-section__grid">
        {control('name', 'Name *', 'z. B. LED-Scheinwerfer')}
        <Select label="Art" value={draft.kind} onChange={event => setDraft(current => ({ ...current, kind: event.target.value as ArticleKind }))} options={Object.entries(kindLabels).map(([value, label]) => ({ value, label }))} />
        {!id ? control('quantity', 'Gesamtmenge *', '1') : <p>Gesamtmenge: {equipment?.quantity_total}. Änderungen erfolgen in der Geräteansicht über Bestandsbewegungen.</p>}
        <Select label="Kategorie" placeholder="Keine Kategorie" value={draft.category} onChange={event => field('category', event.target.value)} options={categories.map(item => ({ value: item.id, label: item.name }))} />
        <Select label="Equipment-Typ" placeholder="Kein Typ" value={draft.type} onChange={event => field('type', event.target.value)} options={types.map(item => ({ value: item.id, label: item.name }))} />
        {control('sku', 'Artikelnummer (SKU)', 'Optional')}{control('barcode', 'Barcode', 'Leer lassen: wird automatisch erzeugt')}
        {control('serial', 'Seriennummer')}{control('manufacturer', 'Hersteller')}{control('model', 'Modell')}
      </div>
      <IndustryFields rows={extra} onChange={setExtra} />
      <h2 className="form-section__title">Einheit und Mindestbestand</h2>
      {draft.kind === 'consumable' && <p>Verbrauchsmaterial wird bei der Ausgabe für ein Projekt abgezogen und gilt nie als ausstehend. Reste lassen sich zurücklegen, Nachschub buchen Sie als Wareneingang.</p>}
      <div className="form-section__grid">
        <Input label="Einheit" list="equipment-units" maxLength={20} value={draft.unit} onChange={event => field('unit', event.target.value)} />
        <datalist id="equipment-units">{units.map(unit => <option key={unit} value={unit} />)}</datalist>
        <Input label="Mindestbestand" inputMode="numeric" value={draft.minimum} onChange={event => field('minimum', event.target.value)} placeholder="Leer lassen: keine Warnung" helperText="Sie werden gewarnt, sobald weniger einsatzbereit im Lager liegt." />
      </div>
      <TextArea label="Beschreibung" value={draft.description} onChange={event => field('description', event.target.value)} rows={3} />
      <h2 className="form-section__title">Preise und Maße</h2>
      <div className="form-section__grid">
        {draft.kind === 'consumable' ? control('day', 'Verkaufspreis je Einheit (€)') : <>{control('day', 'Tagespreis (€)')}{control('week', 'Wochenpreis (€)')}</>}
        {control('replacement', 'Ersatzwert (€)')}{control('purchase', 'Einkaufspreis (€)')}
        {control('weight', 'Gewicht (kg)')}{control('length', 'Tiefe/Länge (cm)')}
        {control('width', 'Breite (cm)')}{control('height', 'Höhe (cm)')}
        <Input label="Kaufdatum" type="date" value={draft.purchaseDate} onChange={event => field('purchaseDate', event.target.value)} />
      </div>
      <TextArea label="Notizen" value={draft.notes} onChange={event => field('notes', event.target.value)} rows={2} />
      {webshop && <>
        <h2 className="form-section__title">Webshop</h2>
        {draft.type ? <p>Geräte mit Gerätetyp erscheinen im Webshop gemeinsam als ein Artikel. Schalter, Text und Fotos des Typs finden Sie unter <Link to="/webshop/angebot">Webshop → Was steht im Shop</Link>.</p> : <>
        <label className="shop-toggle"><input type="checkbox" checked={draft.shop} onChange={event => setDraft(current => ({ ...current, shop: event.target.checked }))} /> Dieses Gerät im Webshop zeigen</label>
        <TextArea label="Beschreibung für den Webshop" value={draft.shopText} maxLength={5000} onChange={event => field('shopText', event.target.value)} rows={4} placeholder="Leer lassen: Es erscheint nur der Name." />
        {id ? <ShopPhotos id={id} visible={draft.shop} /> : <p>Fotos fügen Sie nach dem Speichern in der Geräteansicht hinzu.</p>}
        </>}
      </>}
      <ExtraFieldsEditor rows={extra.filter(row => !ownNames.includes(row.key))} onChange={rows => setExtra(current => [...current.filter(row => ownNames.includes(row.key)), ...rows])} />
      {!id && <p>Lagerplatz und RFID-Etikett ordnen Sie nach dem Speichern in der Geräteansicht zu.</p>}
      <div className="form-section__footer">
        <button type="button" className="btn btn--secondary" onClick={() => navigate(-1)}>Abbrechen</button>
        <button type="submit" className="btn btn--primary" disabled={busy || !!equipmentMasterdata.pending()}>{busy ? 'Wird gespeichert…' : id ? 'Änderungen speichern' : 'Gerät anlegen'}</button>
      </div>
    </form>}
  </div>
}

function EquipmentFormPage() {
  const sessionId = useAuthStore(state => state.sessionId)
  return <EquipmentFormSession key={sessionId} sessionId={sessionId} />
}

export default EquipmentFormPage
