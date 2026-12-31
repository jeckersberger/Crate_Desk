import { useState } from 'react'
import { SearchPicker } from '../../components/SearchPicker/SearchPicker'
import { usePermissions } from '../../services/roles'
import { searchCustomers } from '../../services/projects'
import { useAuthStore } from '../../stores/authStore'
import type { CustomerRef } from '../../types/projectCreation'
import { NewCustomerDialog } from '../Contacts/NewCustomerDialog'

interface CustomerSelectProps { value: CustomerRef | null; onChange: (customer: CustomerRef | null) => void }

export function CustomerSelect({ value, onChange }: CustomerSelectProps) {
  const session = useAuthStore(state => state.sessionId)
  const { write } = usePermissions()
  const [creating, setCreating] = useState<string | null>(null)
  return <>
    <SearchPicker id="project-customer" label="Kunde" value={value} onChange={onChange} placeholder="Kein Kunde – tippen zum Suchen"
      source={['customer-select', session]} search={searchCustomers} create={write ? { label: 'Neuen Kunden anlegen', onCreate: setCreating } : undefined} />
    {creating !== null && <NewCustomerDialog name={creating} onClose={() => setCreating(null)}
      onSaved={({ id, company_name: name, email, phone }) => { setCreating(null); onChange({ id, name, email, phone }) }} />}
  </>
}
