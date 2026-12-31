import { Outlet } from 'react-router-dom'
import { usePermissions } from '../services/roles'
import ErrorState from './ErrorState/ErrorState'

/** Pages with invoices, expenses and other money; the services refuse other roles as well. */
export default function ManagerArea({ what = 'Finanzen' }: { what?: string }) {
  return usePermissions().manage ? <Outlet /> : <ErrorState title="Kein Zugriff" description={`${what} können nur Administratoren und Manager einsehen.`} />
}
