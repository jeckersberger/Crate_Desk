import { api } from './api'

export interface AIStatus { configured: boolean; model: string }
export interface AIAnswer { content: string; model: string; tokens_used: number }
export interface AssetProposal { name: string; category: string; manufacturer: string; model: string; description: string }

type Row = Record<string, unknown>
const isRow = (value: unknown): value is Row => typeof value === 'object' && value !== null && !Array.isArray(value)
const text = (value: unknown) => typeof value === 'string' ? value : ''

export const aiApi = {
  status: async (): Promise<AIStatus> => {
    const raw: unknown = (await api.get('/api/v1/ai/status')).data
    if (!isRow(raw) || typeof raw.configured !== 'boolean') throw new Error('Der Stand des KI-Dienstes ist unvollständig.')
    return { configured: raw.configured, model: text(raw.model) }
  },
  /** briefing ersetzt die allgemeine Aufgabe, zum Beispiel durch die Anleitungen der Hilfe. */
  ask: async (message: string, briefing?: string): Promise<AIAnswer> => {
    const raw: unknown = (await api.post('/api/v1/ai/complete', {
      system_prompt: briefing ?? 'Du hilfst Mitarbeitern eines Verleihs. Antworte in der Sprache der Frage, knapp und sachlich. Du hast keinen Zugriff auf Firmendaten; sage das, wenn danach gefragt wird.',
      user_message: message,
      max_tokens: 2048,
    }, { timeout: 65_000 })).data
    if (!isRow(raw) || !text(raw.content).trim()) throw new Error('Der KI-Dienst hat keine Antwort geliefert.')
    return { content: text(raw.content), model: text(raw.model), tokens_used: typeof raw.tokens_used === 'number' ? raw.tokens_used : 0 }
  },
  describeAsset: async (description: string): Promise<AssetProposal> => {
    const raw: unknown = (await api.post('/api/v1/ai/smart-asset', { description }, { timeout: 65_000 })).data
    if (!isRow(raw)) throw new Error('Der KI-Dienst hat keinen Vorschlag geliefert.')
    return { name: text(raw.name), category: text(raw.category), manufacturer: text(raw.manufacturer), model: text(raw.model), description: text(raw.description) }
  },
}
