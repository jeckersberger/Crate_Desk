import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import { wireError } from '../../services/moduleWire'
import { priceRulesApi, type DurationTier, type PriceRule } from '../../services/priceRules'
import { usePermissions } from '../../services/roles'
import { toast } from '../../utils/toasts'
import { Card, Loaded } from '../Invoices/financeViews'
import { BillingDayCard } from './BillingDayCard'
import { PriceExample } from './PriceExample'
import { PriceRuleDialog } from './PriceRuleDialog'
import { readTiers, tierDraft } from './priceDraft'
import { describeRule } from './priceRuleText'
import { TierFields } from './TierFields'
import './Prices.scss'

/** Übliche Werte der Veranstaltungstechnik als Startpunkt; gespeichert wird erst auf Knopfdruck. */
const EXAMPLE: DurationTier[] = [
  { from_days: 1, kind: 'factor', value: 10_000, extra_per_day: 0 }, { from_days: 2, kind: 'factor', value: 15_000, extra_per_day: 3_000 }, { from_days: 7, kind: 'factor', value: 30_000, extra_per_day: 2_000 },
]

function Factors({ saved, editable }: { saved: DurationTier[]; editable: boolean }) {
  const client = useQueryClient()
  const [tiers, setTiers] = useState(() => saved.map(tierDraft))
  const [tried, setTried] = useState(false)
  let factors: DurationTier[] | undefined, problem = ''
  try { factors = readTiers(tiers) } catch (error) { problem = wireError(error) }
  const save = useMutation({
    mutationFn: (input: DurationTier[]) => priceRulesApi.saveFactors(input),
    onSuccess: result => { setTiers(result.map(tierDraft)); toast.success('Mietfaktoren gespeichert'); client.setQueryData(['price-rules', 'factors'], result) },
  })
  const last = factors?.[factors.length - 1]
  const unsaved = !!problem || JSON.stringify(factors) !== JSON.stringify(saved)

  return (
    <Card title="Allgemeine Mietfaktoren">
      <p className="module-hint">Der Faktor wird mit dem Tagespreis malgenommen: Bei 100 € am Tag und Faktor 1,5 kosten zwei Tage 150 €. „Je weiterer Tag“ kommt für jeden Tag bis zur nächsten Zeile hinzu. Ohne Einträge zählen Tages- und Wochenpreis.</p>
      <form className="module-ui price-ui" noValidate onSubmit={event => { event.preventDefault(); setTried(true); if (factors) save.mutate(factors) }}>
        {tiers.length === 0 && <p>Noch keine Mietfaktoren eingetragen.</p>}
        <TierFields id="factor" tiers={tiers} factorsOnly disabled={!editable || save.isPending} onChange={next => { setTried(false); save.reset(); setTiers(next) }} />
        {last && last.extra_per_day === 0 && <p className="module-hint" role="note">Ab {last.from_days} {last.from_days === 1 ? 'Tag' : 'Tagen'} bleibt der Preis gleich, egal wie lange die Miete dauert. Soll er weiter steigen, bitte in der letzten Zeile „Je weiterer Tag“ ausfüllen.</p>}
        <PriceExample id="factor-example" factors={factors} problem={problem} />
        {tried && problem && <p className="module-alert" role="alert">{problem}</p>}
        {save.error && <p className="module-alert" role="alert">Die Mietfaktoren wurden nicht gespeichert. {wireError(save.error)}</p>}
        {editable && <div className="module-actions">
          {unsaved && <span className="module-hint">Noch nicht gespeichert</span>}
          {tiers.length === 0 && <button type="button" className="btn btn--secondary" onClick={() => setTiers(EXAMPLE.map(tierDraft))}>Beispielwerte einsetzen</button>}
          <button type="submit" className="btn btn--primary" disabled={save.isPending || !unsaved}>{save.isPending ? 'Wird gespeichert…' : 'Mietfaktoren speichern'}</button>
        </div>}
      </form>
    </Card>
  )
}

function Rules({ rules, editable }: { rules: PriceRule[]; editable: boolean }) {
  const client = useQueryClient()
  const [editing, setEditing] = useState<PriceRule | 'new' | null>(null)
  const [deleting, setDeleting] = useState<PriceRule | null>(null)
  const remove = useMutation({
    mutationFn: (rule: PriceRule) => priceRulesApi.remove(rule.id),
    onSuccess: () => { setDeleting(null); toast.success('Preisregel gelöscht'); void client.invalidateQueries({ queryKey: ['price-rules'] }) },
    onError: error => { toast.error('Preisregel wurde nicht gelöscht', wireError(error)) },
  })
  return (
    <Card title="Preisregeln" actions={editable && <button type="button" className="btn btn--primary" onClick={() => setEditing('new')}>+ Neue Preisregel</button>}>
      <p className="module-hint">Eine Regel legt eigene Preise, Staffeln oder Rabatte für ein Gerät oder eine ganze Kategorie fest. Für Unterkategorien gilt sie mit, solange dort keine eigene Regel steht.</p>
      {rules.length === 0 ? <p>Noch keine Preisregeln angelegt.</p> : (
        <ul className="price-rules">{rules.map(rule => (
          <li key={rule.id}>
            <div>
              <strong>{rule.equipment_id ? <Link to={`/equipment/${rule.equipment_id}`}>{rule.target_name}</Link> : rule.target_name}</strong>
              <span className="module-hint"> {rule.equipment_id ? 'Gerät' : 'Kategorie'}{!rule.is_active && ' · nicht aktiv'}</span>
              {describeRule(rule).map(line => <p key={line}>{line}</p>)}
            </div>
            {editable && <div className="module-actions">
              <button type="button" className="btn btn--secondary btn--sm" aria-label={`Preisregel ${rule.target_name} bearbeiten`} onClick={() => setEditing(rule)}>Bearbeiten</button>
              <button type="button" className="btn btn--secondary btn--sm" aria-label={`Preisregel ${rule.target_name} löschen`} onClick={() => setDeleting(rule)}>Löschen</button>
            </div>}
          </li>
        ))}</ul>
      )}
      {editing && <PriceRuleDialog rule={editing === 'new' ? undefined : editing} onClose={() => setEditing(null)} />}
      <ConfirmationDialog isOpen={!!deleting} title="Preisregel löschen?" confirmLabel="Löschen" danger busy={remove.isPending} onConfirm={() => deleting && remove.mutate(deleting)} onClose={() => setDeleting(null)}>
        <p>Für „{deleting?.target_name}“ gelten danach wieder die allgemeinen Preise. Vorhandene Angebote und Rechnungen ändern sich nicht.</p>
      </ConfirmationDialog>
    </Card>
  )
}

export default function PricesPage() {
  const { manage } = usePermissions()
  const factors = useQuery({ queryKey: ['price-rules', 'factors'], queryFn: priceRulesApi.factors, refetchOnWindowFocus: false })
  const billing = useQuery({ queryKey: ['price-rules', 'billing-day'], queryFn: priceRulesApi.billingDay, refetchOnWindowFocus: false })
  const rules = useQuery({ queryKey: ['price-rules', 'list'], queryFn: priceRulesApi.list })
  return (
    <div className="module-ui">
      <header className="module-head"><div><h1 className="page-title">Preise</h1><p className="module-hint">Mietpreise für Angebote und Rechnungen. Im Beleg lässt sich jeder Preis von Hand ändern.</p></div></header>
      <Card title="Welcher Preis gilt?">
        <ol>
          <li>Preisregel für das Gerät</li>
          <li>Preisregel für seine Kategorie</li>
          <li>Allgemeine Mietfaktoren</li>
          <li>Tages- und Wochenpreis, die beim Gerät eingetragen sind</li>
        </ol>
        <p className="module-hint">Es zählt der erste Punkt, der zutrifft. Volle Wochen kosten den Wochenpreis, übrige Tage den Tagespreis, aber nie mehr als eine weitere Woche. Danach folgen Mengenrabatt, Saison und zuletzt der Rabatt des Kunden.</p>
      </Card>
      <Loaded query={billing} failed="Die Zählweise der Miettage konnte nicht geladen werden">{data => <BillingDayCard saved={data} editable={manage} />}</Loaded>
      <Loaded query={factors} failed="Mietfaktoren konnten nicht geladen werden">{data => <Factors saved={data} editable={manage} />}</Loaded>
      <Loaded query={rules} failed="Preisregeln konnten nicht geladen werden">{data => <Rules rules={data} editable={manage} />}</Loaded>
      {!manage && <p className="module-hint">Preise dürfen nur Administratoren und Manager ändern.</p>}
    </div>
  )
}
