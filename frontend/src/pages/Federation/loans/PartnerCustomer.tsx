import { useQuery } from '@tanstack/react-query'
import { searchCustomers } from '../../../services/projects'
import type { CustomerRef } from '../../../types/projectCreation'
import { CustomerSelect } from '../../Projects/CustomerSelect'

/** Welcher Kunde ist diese Partnerfirma? Gleiche Namen sind nur ein Vorschlag, wählen muss ein Mensch. */
export function PartnerCustomer({ partnerName, value, onChange }: { partnerName: string; value: CustomerRef | null; onChange: (customer: CustomerRef | null) => void }) {
  const similar = useQuery({ queryKey: ['customer-select', 'partner', partnerName], queryFn: () => searchCustomers(partnerName), enabled: !value, staleTime: 60_000 })
  return (
    <div className="loan-customer">
      <CustomerSelect value={value} onChange={onChange} />
      {!value && !!similar.data?.items.length && <p className="module-hint">Vorschlag: {similar.data.items.slice(0, 3).map(customer =>
        <button key={customer.id} type="button" className="btn btn--secondary btn--sm" onClick={() => onChange(customer)}>{customer.name}</button>)}</p>}
    </div>
  )
}
