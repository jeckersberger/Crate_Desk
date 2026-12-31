import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { Modal } from '../../components/Modal/Modal'
import type { PickerItem } from '../../components/SearchPicker/SearchPicker'
import { categoryApi } from '../../services/api'
import { wireError } from '../../services/moduleWire'
import { priceRulesApi, type PriceRule, type PriceRuleInput } from '../../services/priceRules'
import type { Category } from '../../types/equipment'
import { toast } from '../../utils/toasts'
import { EquipmentPicker } from '../Projects/tabs/EquipmentPicker'
import { PriceExample } from './PriceExample'
import { emptyQuantity, emptyRule, emptyTier, readPrices, readRule, ruleDraft, type DurationMode, type QuantityDraft, type RuleDraft } from './priceDraft'
import { TierFields } from './TierFields'
import './Prices.scss'

const MODES: { value: DurationMode; label: string }[] = [
  { value: 'plain', label: 'Tages- und Wochenpreis' }, { value: 'company', label: 'Allgemeine Mietfaktoren der Firma' }, { value: 'tiers', label: 'Eigene Staffeln' },
]

interface DialogProps {
  /** Vorhandene Regel zum Ändern. */
  rule?: PriceRule
  /** Festes Ziel, wenn die Regel von einem Gerät aus angelegt wird. */
  equipment?: PickerItem
  dayPrice?: number
  weekPrice?: number
  onClose: () => void
}

interface PartProps { draft: RuleDraft; change: (values: Partial<RuleDraft>) => void }

function Target({ draft, change }: PartProps) {
  const categories = useQuery({ queryKey: ['price-categories'], queryFn: () => categoryApi.list() as Promise<Category[]> })
  return (
    <div className="module-grid">
      <Select id="rule-target" label="Gilt für" value={draft.target} options={[{ value: 'category', label: 'Alle Geräte einer Kategorie' }, { value: 'equipment', label: 'Ein einzelnes Gerät' }]}
        onChange={event => change({ target: event.target.value as RuleDraft['target'] })} />
      {draft.target === 'category'
        ? <Select id="rule-category" label="Kategorie" placeholder="Bitte wählen" value={draft.category} error={categories.error ? wireError(categories.error) : undefined}
          options={(categories.data ?? []).map(item => ({ value: item.id, label: item.name }))} onChange={event => change({ category: event.target.value })} />
        : <EquipmentPicker id="rule-equipment" label="Gerät" value={draft.equipment} onChange={equipment => change({ equipment })} />}
    </div>
  )
}

function Quantities({ draft, change }: PartProps) {
  const update = (key: string, values: Partial<QuantityDraft>) => change({ quantities: draft.quantities.map(row => row.key === key ? { ...row, ...values } : row) })
  return (
    <fieldset className="module-group">
      <legend>Mengenrabatt</legend>
      {draft.quantities.map((row, index) => (
        <div key={row.key} className="price-row">
          <Input id={`quantity-${index + 1}-from`} label="Ab Stückzahl" inputMode="numeric" value={row.from} onChange={event => update(row.key, { from: event.target.value })} />
          <Input id={`quantity-${index + 1}-discount`} label="Rabatt %" inputMode="decimal" value={row.discount} onChange={event => update(row.key, { discount: event.target.value })} />
          <button type="button" className="btn btn--secondary btn--sm" aria-label={`Mengenrabatt ${index + 1} entfernen`} onClick={() => change({ quantities: draft.quantities.filter(entry => entry.key !== row.key) })}>Entfernen</button>
        </div>
      ))}
      <div className="module-actions"><button type="button" className="btn btn--secondary btn--sm" disabled={draft.quantities.length >= 50} onClick={() => change({ quantities: [...draft.quantities, emptyQuantity()] })}>+ Mengenrabatt hinzufügen</button></div>
    </fieldset>
  )
}

function Season({ draft, change }: PartProps) {
  return (
    <fieldset className="module-group">
      <legend>Saison</legend>
      <label className="price-check"><input type="checkbox" checked={draft.season} onChange={event => change({ season: event.target.checked })} />In einem Zeitraum des Jahres teurer oder günstiger</label>
      {draft.season && <>
        <div className="module-grid">
          <Input id="season-start" type="date" label="Von" value={draft.seasonStart} onChange={event => change({ seasonStart: event.target.value })} />
          <Input id="season-end" type="date" label="Bis" value={draft.seasonEnd} onChange={event => change({ seasonEnd: event.target.value })} />
          <Select id="season-adjust" label="Änderung" value={draft.adjust} options={[{ value: 'plus', label: 'Zuschlag' }, { value: 'minus', label: 'Nachlass' }]} onChange={event => change({ adjust: event.target.value as RuleDraft['adjust'] })} />
          <Input id="season-percent" label="Prozent" inputMode="decimal" value={draft.percent} onChange={event => change({ percent: event.target.value })} />
        </div>
        <p className="module-hint">Die Saison wiederholt sich jedes Jahr, das Jahr im Datum spielt keine Rolle. Berechnet werden nur die Miettage, die in der Saison liegen.</p>
      </>}
    </fieldset>
  )
}

export function PriceRuleDialog({ rule, equipment, dayPrice, weekPrice, onClose }: DialogProps) {
  const client = useQueryClient()
  const [draft, setDraft] = useState(() => rule ? ruleDraft(rule) : emptyRule(equipment))
  const [problem, setProblem] = useState('')
  const change = (values: Partial<RuleDraft>) => { setProblem(''); setDraft(current => ({ ...current, ...values })) }
  const save = useMutation({
    mutationFn: (input: PriceRuleInput) => rule ? priceRulesApi.update(rule.id, input) : priceRulesApi.create(input),
    onSuccess: () => { toast.success('Preisregel gespeichert'); void client.invalidateQueries({ queryKey: ['price-rules'] }); onClose() },
  })
  const submit = () => { try { save.mutate(readRule(draft)) } catch (error) { setProblem(wireError(error)) } }

  let prices: PriceRuleInput | undefined, incomplete = ''
  try { prices = readPrices(draft) } catch (error) { incomplete = wireError(error) }

  return (
    <Modal isOpen onClose={save.isPending ? () => undefined : onClose} title={rule ? 'Preisregel bearbeiten' : 'Neue Preisregel'} size="lg">
      <form className="module-ui price-ui" noValidate onSubmit={event => { event.preventDefault(); submit() }}>
        {equipment ? <p>Gilt für <strong>{equipment.name}</strong></p> : <Target draft={draft} change={change} />}
        <fieldset className="module-group">
          <legend>Preise</legend>
          <div className="module-grid">
            <Input id="rule-day" label="Tagespreis (€)" inputMode="decimal" value={draft.day} onChange={event => change({ day: event.target.value })} />
            <Input id="rule-week" label="Wochenpreis (€)" inputMode="decimal" value={draft.week} onChange={event => change({ week: event.target.value })} />
            <Select id="rule-mode" label="Mietdauer berechnen nach" value={draft.mode} options={MODES} onChange={event => { const mode = event.target.value as DurationMode; change({ mode, tiers: mode === 'tiers' && !draft.tiers.length ? [emptyTier('day_price')] : draft.tiers }) }} />
          </div>
          <p className="module-hint">Bleiben beide Preise leer, gelten Tages- und Wochenpreis des jeweiligen Geräts.</p>
          {draft.mode === 'tiers' && <>
            <TierFields id="rule-tier" tiers={draft.tiers} onChange={tiers => change({ tiers })} />
            <p className="module-hint">Es gilt die höchste erreichte Zeile. Bei kürzerer Miete zählen Tages- und Wochenpreis.</p>
          </>}
        </fieldset>
        <Quantities draft={draft} change={change} />
        <Season draft={draft} change={change} />
        <label className="price-check"><input type="checkbox" checked={draft.active} onChange={event => change({ active: event.target.checked })} />Regel ist aktiv</label>
        <PriceExample id="rule-example" rule={prices} problem={incomplete} dayPrice={dayPrice} weekPrice={weekPrice} />
        {problem && <p className="module-alert" role="alert">{problem}</p>}
        {save.error && !problem && <p className="module-alert" role="alert">Die Preisregel wurde nicht gespeichert. {wireError(save.error)}</p>}
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" disabled={save.isPending} onClick={onClose}>Abbrechen</button>
          <button type="submit" className="btn btn--primary" disabled={save.isPending}>{save.isPending ? 'Wird gespeichert…' : 'Speichern'}</button>
        </div>
      </form>
    </Modal>
  )
}
