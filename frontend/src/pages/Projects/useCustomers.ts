import { useQuery } from '@tanstack/react-query'
import { loadCustomers } from '../../services/projects'
import { useAuthStore } from '../../stores/authStore'
import type { CustomerRef } from '../../types/projectCreation'

interface WithCustomer { customer_id?: string | null }

/** Lädt die Kunden zu den angezeigten Projekten, damit überall derselbe Name steht. */
export function useCustomers(projects: WithCustomer[]): Record<string, CustomerRef> {
  const session = useAuthStore(state => state.sessionId)
  const ids = [...new Set(projects.flatMap(project => project.customer_id ? [project.customer_id] : []))].sort()
  const { data } = useQuery({ queryKey: ['project-customers', session, ids], queryFn: () => loadCustomers(ids), enabled: ids.length > 0, staleTime: 60_000 })
  return data ?? {}
}
