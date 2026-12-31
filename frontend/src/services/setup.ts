import axios from 'axios'
import { api } from './api'

export interface SetupInput {
  token: string
  company: { name: string; slug: string }
  address: { street: string; zip: string; city: string; country: string }
  details: { managing_director: string; vat_id: string; trade_register: string }
  admin: { first_name: string; last_name: string; email: string; password: string }
  industry: string
  modules: string[]
}

/** The company exists afterwards; `unsaved` names the details that have to be entered again in the settings. */
export interface SetupOutcome { unsaved: string[] }

async function status(): Promise<{ is_completed: boolean }> {
  try {
    const { data } = await api.get<unknown>('/api/v1/setup/status')
    return { is_completed: !(typeof data === 'object' && data !== null && 'is_completed' in data && data.is_completed === false) }
  } catch {
    // An unreachable server must not send existing installations into the setup.
    return { is_completed: true }
  }
}

/** Creates company and administrator, then stores the remaining details in a session that is closed again. */
async function complete(input: SetupInput): Promise<SetupOutcome> {
  const { data } = await api.post<{ tokens?: { access_token?: string; refresh_token?: string } }>('/api/v1/setup/complete', {
    token: input.token, company: input.company, admin: input.admin, industry: input.industry,
  })
  const accessToken = data.tokens?.access_token
  const later: Array<[label: string, path: string, body: object]> = [
    ['Anschrift', '/api/v1/tenants/current', { address_street: input.address.street, address_zip: input.address.zip, address_city: input.address.city, address_country: input.address.country, vat_id: input.details.vat_id }],
    ['Firmenangaben', '/api/v1/config/company.details', { value: { tax_number: '', ...input.details } }],
    ['Module', '/api/v1/config/modules.enabled', { value: input.modules }],
    ['Branche', '/api/v1/config/industry_profile', { value: input.industry }],
  ]
  if (!accessToken) return { unsaved: later.map(([label]) => label) }

  // Plain axios: nobody is signed in here yet, so the session handling of `api` does not apply.
  const headers = { Authorization: `Bearer ${accessToken}` }
  const results = await Promise.allSettled(later.map(([, path, body]) => axios.put(path, body, { baseURL: api.defaults.baseURL, headers })))
  if (data.tokens?.refresh_token) {
    await axios.post('/api/v1/auth/logout', { refresh_token: data.tokens.refresh_token }, { baseURL: api.defaults.baseURL }).catch(() => undefined)
  }
  return { unsaved: later.flatMap(([label], index) => results[index].status === 'rejected' ? [label] : []) }
}

export const setupApi = { status, complete }
