import { useState, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Input } from '../../../components/Form/Input'
import { Select } from '../../../components/Form/Select'
import { Modal } from '../../../components/Modal/Modal'
import { SearchPicker, type PickerItem } from '../../../components/SearchPicker/SearchPicker'
import { categoryApi } from '../../../services/api'
import { fetchPage, moneyInput, parseMoney } from '../../../services/finance'
import { lendingService } from '../../../services/loans'
import { wireError, wireReader } from '../../../services/moduleWire'
import { shopStaffApi } from '../../../services/shopStaff'
import type { Partner } from '../../../types/federation'
import { shareKinds, type Share, type ShareKind } from '../../../types/loan'
import { toast } from '../../../utils/toasts'

const inName = (term: string) => (item: PickerItem) => item.name.toLocaleLowerCase('de').includes(term.toLocaleLowerCase('de'))

/** Sucht das, was freigegeben werden soll; Leihgeräte anderer Firmen sind nie dabei. */
async function findShared(kind: ShareKind, term: string): Promise<{ items: PickerItem[]; total: number }> {
  if (kind === 'category') {
    const raw: unknown = await categoryApi.list()
    const items = wireReader({ rows: raw }, 'Kategorien').list('rows', row => { const r = wireReader(row, 'Kategorien'); return { id: r.id('id'), name: r.text('name') } }).filter(inName(term))
    return { items, total: items.length }
  }
  if (kind === 'device') return fetchPage('/api/v1/equipment', { page: 1, per_page: 50, loan: false, ...(term ? { search: term, search_sku: true } : {}) }, 'Geräte', raw => {
    const r = wireReader(raw, 'Geräte')
    return { id: r.id('id'), name: r.text('name'), detail: [r.optional('sku', r.text), r.optional('barcode', r.text)].filter(Boolean).join(' · ') }
  })
  const { items, total } = await shopStaffApi.offer({ search: term, kind, visible: '', page: 1 })
  return { items: items.map(({ id, name, category }) => ({ id, name, detail: category })), total }
}

/** Eine Freigabe oder Ausnahme anlegen oder ändern. */
export function ShareDialog({ share, partners, onClose }: { share?: Share; partners: Partner[]; onClose: () => void }) {
  const client = useQueryClient()
  const [kind, setKind] = useState<ShareKind>(share?.kind ?? 'category')
  const [item, setItem] = useState<PickerItem | null>(share ? { id: share.ref_id, name: share.label } : null)
  const [partner, setPartner] = useState(share?.partner_id ?? ''), [excluded, setExcluded] = useState(share?.excluded ? 'no' : 'yes')
  const [price, setPrice] = useState(share?.day_price == null ? '' : moneyInput(share.day_price)), [problem, setProblem] = useState('')
  const priced = excluded === 'yes' && kind !== 'category'
  const save = useMutation({
    mutationFn: lendingService.saveShare,
    onSuccess: async saved => { toast.success(saved.excluded ? 'Ausnahme gespeichert' : 'Freigabe gespeichert', saved.label); await client.invalidateQueries({ queryKey: ['federation'] }); onClose() },
    onError: error => setProblem(wireError(error)),
  })
  const submit = (event: FormEvent) => {
    event.preventDefault()
    const cents = priced && price.trim() ? parseMoney(price) : null
    if (!item) return setProblem('Bitte auswählen, worum es geht.')
    if (priced && price.trim() && (cents === null || cents < 0)) return setProblem('Bitte einen gültigen Tagespreis angeben, zum Beispiel 45,00.')
    setProblem('')
    save.mutate({ partner_id: partner || null, kind, ref_id: item.id, label: item.name, excluded: excluded === 'no', day_price: cents })
  }
  return (
    <Modal isOpen onClose={save.isPending ? () => undefined : onClose} title={share ? 'Freigabe ändern' : 'Freigabe hinzufügen'}>
      <form className="module-ui" onSubmit={submit} noValidate>
        {problem && <p className="module-alert" role="alert">{problem}</p>}
        <div>
          <Select id="share-mode" label="Was soll gelten?" value={excluded} onChange={event => setExcluded(event.target.value)} options={[{ value: 'yes', label: 'Partner dürfen es sehen und anfragen' }, { value: 'no', label: 'Ausnahme: nie zeigen' }]} />
          {share ? <p><strong>{share.label || 'Ohne Namen'}</strong> <span className="module-hint">({shareKinds[share.kind]})</span></p> : <>
            <Select id="share-kind" label="Art" value={kind} onChange={event => { setKind(event.target.value as ShareKind); setItem(null) }} options={Object.entries(shareKinds).map(([value, label]) => ({ value, label }))} />
            <SearchPicker id="share-item" label={shareKinds[kind]} value={item} onChange={setItem} source={['share-choice', kind]} search={term => findShared(kind, term)} required />
          </>}
          <Select id="share-partner" label="Für wen?" value={partner} disabled={!!share} onChange={event => setPartner(event.target.value)} options={[{ value: '', label: 'Alle verbundenen Partner' }, ...partners.map(({ id, partner_name }) => ({ value: id, label: `Nur ${partner_name}` }))]} />
          {priced && <Input id="share-price" label="Fester Tagespreis netto je Stück (€)" inputMode="decimal" placeholder="Leer = üblicher Mietpreis" value={price} onChange={event => setPrice(event.target.value)} helperText="Er gilt statt des üblichen Mietpreises und ohne weiteren Nachlass." />}
        </div>
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" disabled={save.isPending} onClick={onClose}>Abbrechen</button>
          <button type="submit" className="btn btn--primary" disabled={save.isPending}>{save.isPending ? 'Wird gespeichert…' : 'Speichern'}</button>
        </div>
      </form>
    </Modal>
  )
}
