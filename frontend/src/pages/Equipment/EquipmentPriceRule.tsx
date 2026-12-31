import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { priceRulesApi } from '../../services/priceRules'
import { usePermissions } from '../../services/roles'
import { Loaded } from '../Invoices/financeViews'
import { PriceRuleDialog } from './PriceRuleDialog'
import { describeRule } from './priceRuleText'

interface EquipmentPriceRuleProps { id: string; name: string; /** Euro wie in den Stammdaten. */ dayPrice?: number; weekPrice?: number }

const cents = (euro?: number) => Math.round((euro ?? 0) * 100)

/** Eigene Preisregel eines Geräts auf seiner Detailseite. */
export function EquipmentPriceRule({ id, name, dayPrice, weekPrice }: EquipmentPriceRuleProps) {
  const { manage } = usePermissions()
  const [editing, setEditing] = useState(false)
  const rules = useQuery({ queryKey: ['price-rules', 'equipment', id], queryFn: () => priceRulesApi.forEquipment(id) })
  return (
    <section className="detail-card module-ui" aria-label="Preisregel" style={{ marginTop: 'var(--spacing-4)' }}>
      <h2 className="detail-card__title">Preisregel</h2>
      <Loaded query={rules} failed="Preisregel konnte nicht geladen werden">{data => {
        const rule = data.find(entry => entry.is_active) ?? data[0]
        return <>
          {rule ? <div>{describeRule(rule).map(line => <p key={line}>{line}</p>)}{!rule.is_active && <p className="module-hint">Diese Regel ist nicht aktiv.</p>}</div>
            : <p className="module-hint">Dieses Gerät hat keine eigene Regel. Es gelten die Regel seiner Kategorie, die allgemeinen Mietfaktoren oder Tages- und Wochenpreis.</p>}
          <div className="module-actions">
            <Link className="btn btn--secondary btn--sm" to="/equipment/prices">Alle Preise</Link>
            {manage && <button type="button" className="btn btn--primary btn--sm" onClick={() => setEditing(true)}>{rule ? 'Regel bearbeiten' : 'Eigene Regel anlegen'}</button>}
          </div>
          {editing && <PriceRuleDialog rule={rule} equipment={{ id, name }} dayPrice={cents(dayPrice) || undefined} weekPrice={cents(weekPrice)} onClose={() => setEditing(false)} />}
        </>
      }}</Loaded>
    </section>
  )
}
