import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { calculateEquipmentPrice } from '../../services/equipmentPricing'
import { counted, formatMoney, today } from '../../services/finance'
import { wireError } from '../../services/moduleWire'

/** Staffel und Saison können den Preis senken oder erhöhen. */
function Change({ amount, less, more }: { amount: number; less: string; more: string }) {
  if (amount === 0) return null
  return <p>{amount < 0 ? `${less}: −` : `${more}: +`}{formatMoney(Math.abs(amount))}</p>
}

export function EquipmentPriceCalculator({ equipmentId }: { equipmentId: string }) {
  const [days, setDays] = useState('1')
  const [quantity, setQuantity] = useState('1')
  const [date, setDate] = useState(today)
  const calculation = useMutation({
    mutationFn: () => calculateEquipmentPrice(equipmentId, Number(days), Number(quantity), date),
  })
  const update = (setter: (value: string) => void, value: string) => {
    calculation.reset()
    setter(value)
  }
  const price = calculation.data

  return (
    <section className="detail-card" aria-label="Preisrechner" style={{ marginTop: 'var(--spacing-4)' }}>
      <h2 className="detail-card__title">Preisrechner</h2>
      <form className="detail-card__content" onSubmit={event => { event.preventDefault(); calculation.mutate() }}>
        <fieldset disabled={calculation.isPending} style={{ border: 0, margin: 0, padding: 0, display: 'grid', gap: 'var(--spacing-3)' }}>
          <Input id="price-days" type="number" label="Anzahl Tage" value={days} min="1" max="3660" step="1" required onChange={event => update(setDays, event.target.value)} />
          <Input id="price-quantity" type="number" label="Stückzahl" value={quantity} min="1" max="100000" step="1" required onChange={event => update(setQuantity, event.target.value)} />
          <Input id="price-date" type="date" label="Mietbeginn" value={date} required onChange={event => update(setDate, event.target.value)} />
          <button className="btn btn--primary" type="submit">{calculation.isPending ? 'Wird berechnet…' : 'Berechnen'}</button>
        </fieldset>
        {calculation.isError && <p role="alert">{wireError(calculation.error)}</p>}
        {price && <div role="status" style={{ marginTop: 'var(--spacing-4)' }}>
          <p>{counted(price.days, 'Tag', 'Tage')} × {price.quantity} Stück × {formatMoney(price.base_price_per_day)}</p>
          <p>Grundpreis: {formatMoney(price.subtotal_base)}</p>
          <Change amount={-price.tier_discount} less="Staffelrabatt" more="Staffelaufschlag" />
          <Change amount={-price.qty_discount} less="Mengenrabatt" more="Mengenaufschlag" />
          <Change amount={price.season_surcharge} less="Saisonnachlass" more="Saisonzuschlag" />
          <p><strong>Gesamt netto: {formatMoney(price.total_net)}</strong></p>
          <p className="form-helper">{price.explanation.join(' · ')}</p>
        </div>}
      </form>
    </section>
  )
}
