import axios from 'axios'
import { api } from './api'
import { parseSignIn, type SignIn } from './auth'

/** Schlüssel für die Authenticator-App; er wird nur während der Einrichtung gezeigt. */
export interface TwoFactorKey { secret: string; uri: string }
export interface TwoFactorState { enabled: boolean; enabledAt: string | null; mandatory: boolean; recoveryCodesLeft: number }

type Row = Record<string, unknown>
const isRow = (value: unknown): value is Row => typeof value === 'object' && value !== null && !Array.isArray(value)
const filled = (value: unknown): value is string => typeof value === 'string' && value.trim() !== ''

function parseKey(raw: unknown): TwoFactorKey {
  if (!isRow(raw) || !filled(raw.secret) || !filled(raw.uri)) throw new Error('Der Schlüssel fehlt in der Serverantwort.')
  return { secret: raw.secret, uri: raw.uri }
}

function parseCodes(raw: unknown): string[] {
  if (!isRow(raw) || !Array.isArray(raw.recovery_codes) || raw.recovery_codes.length === 0 || !raw.recovery_codes.every(filled)) {
    throw new Error('Die Wiederherstellungscodes fehlen in der Serverantwort. Bitte im Profil neue erzeugen.')
  }
  return raw.recovery_codes
}

const login = '/api/v1/auth/login/two-factor'
const own = '/api/v1/auth/two-factor'

/** Zweiter Schritt der Anmeldung; die Zwischenkennung ersetzt hier das Zugangstoken. */
export const secondStepApi = {
  verify: async (challenge: string, code: string): Promise<SignIn> => parseSignIn((await api.post(login, { challenge, code })).data),
  setup: async (challenge: string): Promise<TwoFactorKey> => parseKey((await api.post(`${login}/setup`, { challenge })).data),
  enable: async (challenge: string, code: string): Promise<{ signIn: SignIn; codes: string[] }> => {
    const raw: unknown = (await api.post(`${login}/enable`, { challenge, code })).data
    return { signIn: parseSignIn(raw), codes: parseCodes(raw) }
  },
}

export const twoFactorApi = {
  state: async (): Promise<TwoFactorState> => {
    const raw: unknown = (await api.get(own)).data
    if (!isRow(raw) || typeof raw.enabled !== 'boolean' || typeof raw.mandatory !== 'boolean' || typeof raw.recovery_codes_left !== 'number') {
      throw new Error('Unvollständige Antwort zur Anmeldung in zwei Schritten.')
    }
    return { enabled: raw.enabled, enabledAt: filled(raw.enabled_at) ? raw.enabled_at : null, mandatory: raw.mandatory, recoveryCodesLeft: raw.recovery_codes_left }
  },
  setup: async (password: string): Promise<TwoFactorKey> => parseKey((await api.post(`${own}/setup`, { password })).data),
  enable: async (code: string): Promise<string[]> => parseCodes((await api.post(`${own}/enable`, { code })).data),
  renewCodes: async (password: string, code: string): Promise<string[]> => parseCodes((await api.post(`${own}/recovery-codes`, { password, code })).data),
  disable: async (password: string, code: string): Promise<void> => { await api.post(`${own}/disable`, { password, code }) },

  policy: async (): Promise<boolean> => {
    const raw: unknown = (await api.get(`${own}/policy`)).data
    if (!isRow(raw) || typeof raw.mandatory !== 'boolean') throw new Error('Unvollständige Antwort zur Vorgabe der Firma.')
    return raw.mandatory
  },
  setPolicy: async (mandatory: boolean): Promise<void> => { await api.put(`${own}/policy`, { mandatory }) },
  /** Kennungen der Personen, die den zweiten Schritt eingeschaltet haben. */
  users: async (): Promise<string[]> => {
    const raw: unknown = (await api.get('/api/v1/users/two-factor')).data
    if (!Array.isArray(raw)) throw new Error('Ungültige Liste zur Anmeldung in zwei Schritten.')
    return raw.filter(filled)
  },
  reset: async (userId: string, password: string): Promise<void> => { await api.post(`/api/v1/users/${encodeURIComponent(userId)}/two-factor/reset`, { password }) },
}

/** Meldet, ob die Zwischenkennung verbraucht ist und die Anmeldung von vorn beginnen muss. */
export const signInExpired = (error: unknown): boolean => axios.isAxiosError(error) && error.response?.status === 401
