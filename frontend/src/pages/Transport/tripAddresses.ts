import { useQuery } from '@tanstack/react-query'
import { projectApi } from '../../services/api'
import { usePublicCompany } from '../../services/publicCompany'

export const joinAddress = (street: string, zip: string, city: string) => [street.trim(), [zip, city].map(part => part.trim()).filter(Boolean).join(' ')].filter(Boolean).join(', ')
/** Mehrzeilige Anschriften als eine Zeile, wie sie Karten und Routendienst erwarten. */
export const oneLine = (address: string) => address.split('\n').map(line => line.trim().replace(/,$/, '')).filter(Boolean).join(', ')

/** Vorschläge für eine neue Fahrt: eigene Firma und Veranstaltungsort des Projekts. */
export function useTripAddresses(projectId: string | undefined, enabled = true) {
  const company = usePublicCompany().data
  const venue = useQuery({
    queryKey: ['transport', 'venue', projectId], enabled: enabled && !!projectId, retry: false,
    queryFn: async () => (await projectApi.getById(projectId!)).venue_address?.trim() ?? '',
  })
  return { company: company ? joinAddress(company.street, company.zip, company.city) : '', venue: venue.data ?? '' }
}
