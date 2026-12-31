import { useQuery } from '@tanstack/react-query'
import axios from 'axios'
import { record } from '../types/equipmentStock'

// Without the session handling of the other calls: a failure here must never lead to the sign-in page.
const transport = axios.create({ baseURL: import.meta.env.VITE_API_BASE_URL || '', timeout: 15_000 })

const FIELDS = ['name', 'slug', 'street', 'zip', 'city', 'country', 'phone', 'email', 'vat_id', 'trade_register', 'managing_director', 'hosting', 'imprint_extra', 'privacy_extra'] as const
export type PublicCompany = Record<(typeof FIELDS)[number], string>

/** Company of this installation as everybody may see it; null before the setup. */
export function parsePublicCompany(raw: unknown): PublicCompany | null {
  if (!record(raw) || typeof raw.name !== 'string' || typeof raw.slug !== 'string') return null
  return Object.fromEntries(FIELDS.map(key => [key, typeof raw[key] === 'string' ? raw[key] : ''])) as PublicCompany
}

export function usePublicCompany() {
  return useQuery({
    queryKey: ['public-company'],
    queryFn: async () => {
      const body: unknown = (await transport.get('/api/v1/auth/branding/company')).data
      if (!record(body)) throw new Error('Die Firmendaten sind nicht lesbar.')
      return parsePublicCompany(body.data)
    },
    staleTime: 5 * 60_000,
    retry: 1,
  })
}
