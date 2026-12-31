import { useQueryClient } from '@tanstack/react-query'
import { createPortal } from 'react-dom'
import { customersApi, emptyCustomer } from '../../services/customers'
import type { Customer } from '../../types/customer'
import ContactForm from './ContactForm'

/** Kontakt anlegen, ohne das Formular zu verlassen, in dem er gebraucht wird. */
export function NewCustomerDialog({ name, onSaved, onClose }: { name: string; onSaved: (customer: Customer) => void; onClose: () => void }) {
  const client = useQueryClient()
  return createPortal(
    <ContactForm title="Neuer Kunde" initial={{ ...emptyCustomer(), company_name: name }} save={customersApi.create} onClose={onClose}
      onSaved={customer => {
        for (const key of ['customers', 'customer-select']) void client.invalidateQueries({ queryKey: [key] })
        onSaved(customer)
      }} />,
    document.body,
  )
}
