import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { invoicesApi } from '../../services/invoices'
import { usePermissions } from '../../services/roles'
import type { Invoice } from '../../types/invoice'

export function useMissingDetails(invoice: Invoice) {
  const { manage } = usePermissions()
  return useQuery({
    queryKey: ['finance', 'e-invoice-check', invoice.id], queryFn: () => invoicesApi.checkEInvoice(invoice.id),
    enabled: manage && invoice.status === 'draft' && invoice.e_invoice_format !== '',
  })
}

/** Steht über dem Entwurf, damit niemand erst beim Abschließen von fehlenden Angaben erfährt. */
export function InvoiceReadiness({ invoice }: { invoice: Invoice }) {
  const missing = useMissingDetails(invoice).data?.missing ?? []
  if (missing.length === 0) return null
  return (
    <div className="finance-note" role="note">
      <strong>Vor dem Abschließen fehlt noch:</strong>
      <ul>{missing.map(entry => <li key={entry}>{entry}</li>)}</ul>
      <p><Link to={`/invoices/${invoice.id}/edit`}>Rechnung ergänzen</Link>{missing.some(entry => /Einstellungen|Settings/.test(entry)) && <> · <Link to="/settings/company">Firmendaten öffnen</Link></>}</p>
    </div>
  )
}
