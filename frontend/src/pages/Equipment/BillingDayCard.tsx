import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { wireError } from '../../services/moduleWire'
import { BILLING_DAYS, priceRulesApi, type BillingDay } from '../../services/priceRules'
import { toast } from '../../utils/toasts'
import { Card } from '../Invoices/financeViews'

const explained: Record<BillingDay, string> = {
  calendar: 'Jeder Tag, an dem gemietet wird, zählt ganz. Freitag 12 Uhr bis Samstag 12 Uhr sind zwei Tage.',
  hours24: 'Je angefangene 24 Stunden zählt ein Tag. Freitag 12 Uhr bis Samstag 12 Uhr ist ein Tag, bis Samstag 13 Uhr sind es zwei. Ohne Uhrzeiten ändert sich nichts.',
}

/** Legt fest, wie Miettage gezählt werden. */
export function BillingDayCard({ saved, editable }: { saved: BillingDay; editable: boolean }) {
  const client = useQueryClient()
  const [mode, setMode] = useState(saved)
  const save = useMutation({
    mutationFn: () => priceRulesApi.saveBillingDay(mode),
    onSuccess: result => {
      client.setQueryData(['price-rules', 'billing-day'], result)
      // Alle berechneten Preise hängen von der Zählweise ab.
      for (const key of [['price-preview'], ['rental-price'], ['finance', 'project-rental']]) void client.invalidateQueries({ queryKey: key })
      toast.success('Zählweise der Miettage gespeichert')
    },
  })
  return (
    <Card title="Was zählt als Miettag?">
      <form className="price-ui" onSubmit={event => { event.preventDefault(); save.mutate() }}>
        <div role="radiogroup" aria-label="Was zählt als Miettag?" className="billing-day">
          {(Object.keys(BILLING_DAYS) as BillingDay[]).map(key => (
            <label key={key}>
              <input type="radio" name="billing-day" checked={mode === key} disabled={!editable || save.isPending} onChange={() => { save.reset(); setMode(key) }} />
              <span><strong>{BILLING_DAYS[key]}</strong><small>{explained[key]}</small></span>
            </label>
          ))}
        </div>
        <p className="module-hint">Gilt für neue Angebote, Rechnungen und Preisvorschauen. Bereits gespeicherte Belege ändern sich nicht.</p>
        {save.error && <p className="module-alert" role="alert">Die Zählweise wurde nicht gespeichert. {wireError(save.error)}</p>}
        {editable && <div className="module-actions"><button type="submit" className="btn btn--primary" disabled={save.isPending || mode === saved}>{save.isPending ? 'Wird gespeichert…' : 'Zählweise speichern'}</button></div>}
      </form>
    </Card>
  )
}
