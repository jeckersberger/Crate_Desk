import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TIER_KINDS, type TierKind } from '../../services/priceRules'
import { emptyTier, type TierDraft } from './priceDraft'

const VALUE_LABELS: Record<TierKind, string> = { day_price: 'Preis je Tag (€)', total: 'Preis für den Zeitraum (€)', factor: 'Faktor' }

interface TierFieldsProps {
  id: string
  tiers: TierDraft[]
  onChange: (tiers: TierDraft[]) => void
  /** Die allgemeine Tabelle kennt nur Faktoren. */
  factorsOnly?: boolean
  disabled?: boolean
}

/** Zeilen „ab so vielen Tagen gilt …“ für Mietfaktoren und eigene Staffeln. */
export function TierFields({ id, tiers, onChange, factorsOnly = false, disabled = false }: TierFieldsProps) {
  const change = (key: string, values: Partial<TierDraft>) => onChange(tiers.map(tier => tier.key === key ? { ...tier, ...values } : tier))
  return <>
    {tiers.map((tier, index) => {
      const label = `Zeile ${index + 1}`
      return (
        <fieldset key={tier.key} className="price-row" disabled={disabled}>
          <legend>{label}</legend>
          <Input id={`${id}-${index + 1}-from`} label="Ab Miettagen" inputMode="numeric" value={tier.from} onChange={event => change(tier.key, { from: event.target.value })} />
          {!factorsOnly && <Select id={`${id}-${index + 1}-kind`} label="Berechnung" value={tier.kind} options={Object.entries(TIER_KINDS).map(([value, text]) => ({ value, label: text }))}
            onChange={event => change(tier.key, { kind: event.target.value as TierKind, value: '', extra: '' })} />}
          <Input id={`${id}-${index + 1}-value`} label={VALUE_LABELS[tier.kind]} inputMode="decimal" value={tier.value} onChange={event => change(tier.key, { value: event.target.value })} />
          {tier.kind !== 'day_price' && <Input id={`${id}-${index + 1}-extra`} label={tier.kind === 'factor' ? 'Je weiterer Tag (Faktor)' : 'Je weiterer Tag (€)'} inputMode="decimal" placeholder="0" value={tier.extra} onChange={event => change(tier.key, { extra: event.target.value })} />}
          {!disabled && <button type="button" className="btn btn--secondary btn--sm" aria-label={`${label} entfernen`} onClick={() => onChange(tiers.filter(entry => entry.key !== tier.key))}>Entfernen</button>}
        </fieldset>
      )
    })}
    {!disabled && <div className="module-actions"><button type="button" className="btn btn--secondary btn--sm" disabled={tiers.length >= 50} onClick={() => onChange([...tiers, emptyTier(factorsOnly ? 'factor' : tiers[tiers.length - 1]?.kind)])}>+ Zeile hinzufügen</button></div>}
  </>
}
