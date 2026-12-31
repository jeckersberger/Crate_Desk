import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { datevApi, debtorRange, type DatevDebtor } from '../../services/datev'
import { Loaded } from './financeViews'
import { useFinanceAction } from './useFinanceAction'

const nameOf = (debtor: DatevDebtor) => debtor.customer_name || 'Kunde ohne Rechnung'

function DebtorRow({ debtor, accountLength }: { debtor: DatevDebtor; accountLength: number }) {
  const [value, setValue] = useState(debtor.account_number === null ? '' : String(debtor.account_number))
  const [problem, setProblem] = useState('')
  const save = useFinanceAction({ run: (account: number) => datevApi.saveDebtor(debtor.customer_id, account), done: saved => `Debitorennummer ${saved.account_number} gespeichert`, failed: 'Debitorennummer konnte nicht gespeichert werden' })
  const submit = () => {
    const { first, last } = debtorRange(accountLength), account = /^\d{1,9}$/.test(value.trim()) ? Number(value) : -1
    if (account < first || account > last) return setProblem(`Bitte eine Nummer von ${first} bis ${last} eingeben.`)
    setProblem('')
    save.mutate(account)
  }
  return (
    <tr>
      <td>{nameOf(debtor)}</td>
      <td>
        <form className="finance-inline" noValidate onSubmit={event => { event.preventDefault(); submit() }}>
          <input className="form-input" aria-label={`Debitorennummer ${nameOf(debtor)}`} inputMode="numeric" placeholder="Noch keine" value={value} onChange={event => setValue(event.target.value)} />
          <button type="submit" className="btn btn--secondary btn--sm" disabled={save.isPending || value.trim() === String(debtor.account_number ?? '')}>Speichern</button>
        </form>
        {problem && <small className="is-warning" role="alert">{problem}</small>}
      </td>
    </tr>
  )
}

/** Kunden mit Rechnungen und ihre Nummern; vorhandene der Steuerberatung lassen sich übernehmen. */
export function DatevDebtors({ accountLength }: { accountLength: number }) {
  const debtors = useQuery({ queryKey: ['finance', 'datev-debtors'], queryFn: datevApi.debtors })
  const [term, setTerm] = useState('')
  const wanted = term.trim().toLocaleLowerCase('de-DE')
  return (
    <>
      <p className="module-hint">Führt Ihre Steuerberatung die Kunden bereits, tragen Sie hier deren Nummern vor dem ersten Export ein. Übrige Kunden erhalten beim Export automatisch eine Nummer und behalten sie, auch nach einer Umbenennung.</p>
      <Loaded query={debtors} failed="Debitorennummern konnten nicht geladen werden">
        {rows => {
          const shown = rows.filter(row => `${nameOf(row)} ${row.account_number ?? ''}`.toLocaleLowerCase('de-DE').includes(wanted))
          if (rows.length === 0) return <p className="module-hint">Noch keine Rechnungen für Kunden aus dem Kundenstamm.</p>
          return <>
            <div className="module-filters"><Input id="debtor-search" type="search" label="Suche" placeholder="Kunde oder Nummer" value={term} onChange={event => setTerm(event.target.value)} /></div>
            {shown.length === 0 ? <p className="module-hint">Kein passender Kunde.</p> : (
              <div className="module-table-wrap">
                <table className="module-table">
                  <thead><tr><th>Kunde</th><th>Debitorennummer</th></tr></thead>
                  <tbody>{shown.map(debtor => <DebtorRow key={`${debtor.customer_id}-${debtor.account_number}`} debtor={debtor} accountLength={accountLength} />)}</tbody>
                </table>
              </div>
            )}
          </>
        }}
      </Loaded>
    </>
  )
}
