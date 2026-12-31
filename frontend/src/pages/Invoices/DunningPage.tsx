import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { Input } from '../../components/Form/Input'
import { ConfirmationDialog, Modal } from '../../components/Modal/Modal'
import { formatMoney, moneyInput, parseMoney } from '../../services/finance'
import { dunningApi, openAmount } from '../../services/invoices'
import { usePermissions } from '../../services/roles'
import { DUNNING_LEVEL_LABELS, type DunningConfig, type OverdueInvoice } from '../../types/invoice'
import { DunningDialog, DunningEntryActions } from './DunningSection'
import { Card, FinancePage, invoiceTitle, Loaded, showDay, Stats } from './financeViews'
import { useFinanceAction } from './useFinanceAction'

const dayFields = [['reminder_days', 'Zahlungserinnerung nach (Tagen)'], ['dunning1_days', '1. Mahnung nach (Tagen)'], ['dunning2_days', '2. Mahnung nach (Tagen)']] as const
const feeFields = [['reminder_fee', 'Gebühr Zahlungserinnerung (€)'], ['dunning1_fee', 'Gebühr 1. Mahnung (€)'], ['dunning2_fee', 'Gebühr ab 2. Mahnung (€)']] as const

function ConfigDialog({ config, onClose }: { config: DunningConfig; onClose: () => void }) {
  const [form, setForm] = useState<Record<string, string>>(() => Object.fromEntries([...dayFields.map(([key]) => [key, String(config[key])]), ...feeFields.map(([key]) => [key, moneyInput(config[key])])]))
  const [autoSend, setAutoSend] = useState(config.auto_send)
  const [problem, setProblem] = useState('')
  const save = useFinanceAction({ run: dunningApi.saveConfig, done: 'Mahneinstellungen gespeichert', failed: 'Mahneinstellungen konnten nicht gespeichert werden', after: onClose })
  const submit = () => {
    const next: DunningConfig = { ...config, auto_send: autoSend }
    for (const [key] of dayFields) next[key] = /^\d{1,3}$/.test(form[key].trim()) ? Number(form[key]) : -1
    for (const [key] of feeFields) next[key] = parseMoney(form[key]) ?? -1
    if (next.reminder_days < 1 || next.dunning1_days <= next.reminder_days || next.dunning2_days <= next.dunning1_days) return setProblem('Die Fristen müssen ganze Tage ab 1 sein und von Stufe zu Stufe steigen.')
    if (feeFields.some(([key]) => next[key] < 0)) return setProblem('Bitte gültige Gebühren ab 0 Euro eingeben.')
    setProblem('')
    save.mutate(next)
  }
  const field = (key: string) => ({ id: key, value: form[key], onChange: (event: { target: { value: string } }) => { const { value } = event.target; setForm(current => ({ ...current, [key]: value })) } })
  return (
    <Modal isOpen onClose={onClose} title="Mahneinstellungen">
      <form className="module-ui finance-ui" noValidate onSubmit={event => { event.preventDefault(); submit() }}>
        <div className="module-grid">
          {dayFields.map(([key, label]) => <Input key={key} label={label} inputMode="numeric" {...field(key)} />)}
          {feeFields.map(([key, label]) => <Input key={key} label={label} inputMode="decimal" {...field(key)} />)}
        </div>
        <label className="finance-check"><input type="checkbox" checked={autoSend} onChange={event => setAutoSend(event.target.checked)} />Beim Mahnlauf direkt per E-Mail senden, wenn eine Adresse hinterlegt ist</label>
        {problem && <div className="module-alert" role="alert">{problem}</div>}
        <div className="module-actions"><button type="button" className="btn btn--secondary" onClick={onClose}>Abbrechen</button><button type="submit" className="btn btn--primary" disabled={save.isPending}>Speichern</button></div>
      </form>
    </Modal>
  )
}

function OverdueTable({ rows, manage, onRemind }: { rows: OverdueInvoice[]; manage: boolean; onRemind: (row: OverdueInvoice) => void }) {
  if (rows.length === 0) return <p className="module-hint">Alle Rechnungen sind bezahlt oder noch nicht fällig.</p>
  return (
    <div className="module-table-wrap">
      <table className="module-table">
        <thead><tr><th>Rechnung</th><th>Fällig</th><th className="is-number">Offen</th><th>Letzte Stufe</th><th>Nächste Stufe</th>{manage && <th>Aktion</th>}</tr></thead>
        <tbody>
          {rows.map(row => (
            <tr key={row.invoice.id}>
              <td><Link to={`/invoices/${row.invoice.id}`}>{invoiceTitle(row.invoice)}</Link><small>{row.invoice.customer_name}</small></td>
              <td>{showDay(row.invoice.due_date)}<small className="is-warning">{row.days_overdue === 1 ? 'seit 1 Tag' : `seit ${row.days_overdue} Tagen`}</small></td>
              <td className="is-number">{formatMoney(openAmount(row.invoice))}</td>
              <td>{row.last_level ? DUNNING_LEVEL_LABELS[row.last_level] : 'Noch nicht gemahnt'}</td>
              <td>{row.has_pending ? 'Vorgemerkt' : row.suggested_level ? DUNNING_LEVEL_LABELS[row.suggested_level] : row.last_level === 'dunning_3' ? 'Alle Stufen erreicht' : 'Noch nicht fällig'}{!row.has_pending && row.suggested_fee > 0 && <small>Gebühr {formatMoney(row.suggested_fee)}</small>}</td>
              {manage && <td>{!row.has_pending && row.last_level !== 'dunning_3' && <button type="button" className="btn btn--secondary btn--sm" onClick={() => onRemind(row)}>Mahnen</button>}</td>}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function DunningPage() {
  const { manage } = usePermissions()
  const [reminding, setReminding] = useState<OverdueInvoice | null>(null), [configuring, setConfiguring] = useState(false), [confirming, setConfirming] = useState(false)
  const overdue = useQuery({ queryKey: ['finance', 'overdue'], queryFn: dunningApi.overdue })
  const pending = useQuery({ queryKey: ['finance', 'dunning-pending'], queryFn: dunningApi.pending })
  const config = useQuery({ queryKey: ['finance', 'dunning-config'], queryFn: dunningApi.config })
  const run = useFinanceAction({ run: dunningApi.run, done: created => created.length === 0 ? 'Mahnlauf beendet, keine Mahnung fällig' : created.length === 1 ? 'Mahnlauf beendet, 1 Mahnung erstellt' : `Mahnlauf beendet, ${created.length} Mahnungen erstellt`, failed: 'Mahnlauf fehlgeschlagen', after: () => setConfirming(false) })
  return (
    <FinancePage title="Mahnungen" hint="Überfällige Rechnungen erinnern und mahnen" actions={manage && <>
      <button type="button" className="btn btn--secondary" disabled={!config.data} onClick={() => setConfiguring(true)}>Einstellungen</button>
      <button type="button" className="btn btn--primary" disabled={!config.data} onClick={() => setConfirming(true)}>Mahnlauf starten</button>
    </>}>
      {config.error && <Loaded query={config} failed="Mahneinstellungen konnten nicht geladen werden">{() => null}</Loaded>}
      <Loaded query={overdue} failed="Überfällige Rechnungen konnten nicht geladen werden">
        {rows => <>
          <Stats label="Übersicht" cards={[['Überfällige Rechnungen', rows.length], ['Überfälliger Betrag', formatMoney(rows.reduce((sum, row) => sum + openAmount(row.invoice), 0))]]} />
          <Card title="Überfällige Rechnungen"><OverdueTable rows={rows} manage={manage} onRemind={setReminding} /></Card>
        </>}
      </Loaded>
      <Card title="Vorgemerkte Mahnungen">
        <Loaded query={pending} failed="Vorgemerkte Mahnungen konnten nicht geladen werden">
          {rows => rows.length === 0 ? <p className="module-hint">Nichts zu versenden.</p> : (
            <ul className="module-history">
              {rows.map(entry => (
                <li key={entry.id}>
                  <strong>{DUNNING_LEVEL_LABELS[entry.level]} zu <Link to={`/invoices/${entry.invoice_id}`}>{entry.invoice_number}</Link></strong>
                  <span>{entry.customer_name}, offen {formatMoney(entry.remaining)}{entry.fee_cents > 0 && `, Gebühr ${formatMoney(entry.fee_cents)}`}</span>
                  <DunningEntryActions entry={entry} email={entry.customer_email} manage={manage} />
                </li>
              ))}
            </ul>
          )}
        </Loaded>
      </Card>
      {reminding && <DunningDialog invoiceId={reminding.invoice.id} title={invoiceTitle(reminding.invoice)} email={reminding.invoice.customer_email} onClose={() => setReminding(null)} />}
      {configuring && config.data && <ConfigDialog config={config.data} onClose={() => setConfiguring(false)} />}
      <ConfirmationDialog isOpen={confirming} title="Mahnlauf starten" confirmLabel="Mahnlauf starten" busy={run.isPending} onClose={() => setConfirming(false)} onConfirm={() => run.mutate()}>
        {config.data?.auto_send ? 'Fällige Mahnungen werden erstellt und bei hinterlegter Adresse sofort per E-Mail an die Kunden gesendet.' : 'Fällige Mahnungen werden erstellt und vorgemerkt. Versendet wird erst nach Ihrer Freigabe.'}
      </ConfirmationDialog>
    </FinancePage>
  )
}

export default DunningPage
