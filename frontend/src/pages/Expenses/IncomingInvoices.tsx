import { useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { incomingInvoicesApi, incomingMoney, incomingType } from '../../services/incomingInvoices'
import type { IncomingInvoiceDetail } from '../../types/incomingInvoice'
import { Loaded, Pager, showDay } from '../Invoices/financeViews'
import { useFinanceAction } from '../Invoices/useFinanceAction'
import { ReceiptInput } from './Receipts'

const PER_PAGE = 25

/** Eingangskorb für XRechnung und ZUGFeRD; die Datei bleibt unverändert gespeichert. */
export function IncomingInvoices({ manage, onOpen }: { manage: boolean; onOpen: (invoice: IncomingInvoiceDetail) => void }) {
  const [page, setPage] = useState(1)
  const invoices = useQuery({ queryKey: ['finance', 'incoming', page], queryFn: () => incomingInvoicesApi.list(page, PER_PAGE), placeholderData: keepPreviousData })
  const upload = useFinanceAction({ run: (file: File) => incomingInvoicesApi.upload(file), done: invoice => `E-Rechnung ${invoice.number} gespeichert`, failed: 'E-Rechnung wurde nicht gespeichert', after: onOpen })
  return (
    <>
      <div className="module-head">
        <p className="module-hint">XRechnung als XML oder ZUGFeRD als PDF, höchstens 10 MB. CrateDesk liest die Angaben aus der Datei; Sie prüfen sie und übernehmen sie als Ausgabe.</p>
        {manage && <ReceiptInput label="E-Rechnung hochladen" accept="application/xml,text/xml,application/pdf,.xml,.pdf" busy={upload.isPending} onFile={file => upload.mutate(file)} />}
      </div>
      <Loaded query={invoices} failed="E-Rechnungen konnten nicht geladen werden">
        {data => data.items.length === 0 ? <p className="module-hint">Noch keine E-Rechnungen empfangen.</p> : (
          <>
            <div className="module-table-wrap"><table className="module-table">
              <thead><tr><th>Rechnungssteller</th><th>Nummer</th><th>Art</th><th>Datum</th><th>Stand</th><th className="is-number">Brutto</th></tr></thead>
              <tbody>
                {data.items.map(invoice => (
                  <tr key={invoice.id}>
                    <td><Link to={`/expenses?incoming=${invoice.id}`}>{invoice.seller}</Link></td>
                    <td>{invoice.number}</td>
                    <td>{incomingType(invoice.type_code)}</td>
                    <td>{showDay(invoice.issue_date)}</td>
                    <td>{invoice.expense_ids.length > 0 ? 'Übernommen' : 'Offen'}</td>
                    <td className="is-number">{incomingMoney(invoice.gross, invoice.currency)}</td>
                  </tr>
                ))}
              </tbody>
            </table></div>
            <Pager page={page} perPage={PER_PAGE} total={data.total} onChange={setPage} />
          </>
        )}
      </Loaded>
    </>
  )
}
