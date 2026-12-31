import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { addDays, counted, formatMoney, moneyInput, parseMoney, today } from '../../services/finance'
import { wireError } from '../../services/moduleWire'
import { priceRulesApi, type DurationTier, type PricePreview, type PriceRuleInput } from '../../services/priceRules'

interface PriceExampleProps {
  id: string
  rule?: PriceRuleInput
  factors?: DurationTier[]
  /** Grund, warum die Eingaben noch nicht berechnet werden können. */
  problem?: string
  /** Preise des Geräts in Cent. */
  dayPrice?: number
  weekPrice?: number
}

/** Rechnet ein Beispiel mit den noch nicht gespeicherten Eingaben; das Ergebnis kommt vom Dienst. */
export function PriceExample({ id, rule, factors, problem, dayPrice = 10_000, weekPrice = 0 }: PriceExampleProps) {
  const [form, setForm] = useState({ day: moneyInput(dayPrice), days: '3', quantity: '1', start: today() })
  const field = (name: keyof typeof form) => ({ id: `${id}-${name}`, value: form[name], onChange: (event: { target: { value: string } }) => { const { value } = event.target; setForm(current => ({ ...current, [name]: value })) } })
  // Nennt die Regel eigene Preise, zählt der Preis des Geräts nicht.
  const ownPrice = !!rule && (rule.base_price_day > 0 || rule.base_price_week !== null)
  const day = parseMoney(form.day), days = Number(form.days), quantity = Number(form.quantity)
  const wrong = problem || (day === null || day < 0 ? 'Bitte einen gültigen Tagespreis für das Beispiel eingeben.'
    : !Number.isInteger(days) || days < 1 || days > 3660 || !Number.isInteger(quantity) || quantity < 1 || quantity > 100_000 || !form.start ? 'Bitte Miettage, Stückzahl und Mietbeginn für das Beispiel eingeben.' : '')
  const wanted: PricePreview | null = wrong ? null : { ...(rule ? { rule } : {}), ...(factors ? { factors } : {}), day_price: day ?? 0, week_price: weekPrice, quantity, start_date: form.start, end_date: addDays(form.start, days - 1) }

  const key = JSON.stringify(wanted)
  const [settled, setSettled] = useState(key)
  useEffect(() => { const timer = setTimeout(() => setSettled(key), 300); return () => clearTimeout(timer) }, [key])
  const preview = useQuery({ queryKey: ['price-preview', settled], queryFn: () => priceRulesApi.preview(JSON.parse(settled) as PricePreview), enabled: settled !== 'null', retry: false, staleTime: 60_000 })
  const price = settled === key && !wrong ? preview.data : undefined

  return (
    <fieldset className="module-group">
      <legend>Beispiel</legend>
      <div className="module-grid">
        {!ownPrice && <Input label="Tagespreis des Geräts (€)" inputMode="decimal" {...field('day')} />}
        <Input label="Miettage" inputMode="numeric" {...field('days')} />
        <Input label="Stückzahl" inputMode="numeric" {...field('quantity')} />
        <Input label="Mietbeginn" type="date" {...field('start')} />
      </div>
      {wrong ? <p className="module-hint">{wrong}</p>
        : preview.error && settled === key ? <p role="alert">{wireError(preview.error)}</p>
          : !price ? <p role="status">Beispiel wird berechnet…</p>
            : <div role="status" aria-label="Ergebnis des Beispiels">
              <p><strong>{formatMoney(price.total_net)} netto</strong> für {counted(price.quantity, 'Stück', 'Stück')} und {counted(price.days, 'Tag', 'Tage')}</p>
              <p className="module-hint">{price.explanation.join(' · ')}</p>
            </div>}
    </fieldset>
  )
}
