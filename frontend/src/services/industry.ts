import { create } from 'zustand'
import { INDUSTRY_PROFILES, type DeviceField, type FieldKind, type InspectionTemplate } from '../config/industryProfiles'
import { original } from '../i18n/runtime'
import { readTerms, type Terms } from '../i18n/terms'
import { configValues } from './configValues'

export const INDUSTRY_KEY = 'industry_profile'

/** Was die Branche einer Firma vorgibt und was sie selbst daran geändert hat. */
export interface IndustrySettings { id: string; terms: Terms; fields: DeviceField[]; inspections: InspectionTemplate[] }

export const FIELD_KINDS: Record<FieldKind, string> = { text: 'Text', date: 'Datum', number: 'Zahl' }
export const MAX_FIELDS = 30
export const MAX_INSPECTIONS = 30

const object = (value: unknown): Record<string, unknown> => value && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : {}
const line = (value: unknown, limit: number) => typeof value === 'string' ? value.trim().slice(0, limit) : ''

/** Vorgaben einer Branche. Namen stehen auf Deutsch, damit Benutzer jeder Sprache dieselben Felder sehen. */
export function industryDefaults(id: string): IndustrySettings {
  const profile = INDUSTRY_PROFILES[id]
  return {
    id: profile ? id : '', terms: readTerms(profile?.terms),
    fields: (profile?.fields ?? []).map(field => ({ ...field, name: original(field.name) })),
    inspections: (profile?.inspections ?? []).map(item => ({ name: original(item.name), days: item.days, steps: item.steps.map(original) })),
  }
}

/** Früher stand hier nur der Name der Branche; dann gelten ihre Vorgaben. */
export function readIndustry(raw: unknown): IndustrySettings {
  if (typeof raw === 'string') return industryDefaults(raw)
  const stored = object(raw)
  const base = industryDefaults(typeof stored.id === 'string' ? stored.id : '')
  return {
    id: base.id,
    terms: stored.terms ? readTerms(stored.terms) : base.terms,
    fields: Array.isArray(stored.fields) ? stored.fields.map(object).flatMap(field => {
      const name = line(field.name, 100)
      const kind: FieldKind = field.kind === 'date' || field.kind === 'number' ? field.kind : 'text'
      return name ? [{ name, kind }] : []
    }).slice(0, MAX_FIELDS) : base.fields,
    inspections: Array.isArray(stored.inspections) ? stored.inspections.map(object).flatMap(item => {
      const name = line(item.name, 120), days = Number(item.days)
      return name && Number.isInteger(days) && days >= 1 && days <= 3650 ? [{ name, days, steps: Array.isArray(item.steps) ? item.steps.map(step => line(step, 200)).filter(Boolean) : [] }] : []
    }).slice(0, MAX_INSPECTIONS) : base.inspections,
  }
}

interface IndustryStore { settings: IndustrySettings; setSettings: (settings: IndustrySettings) => void }
const useIndustryStore = create<IndustryStore>(set => ({ settings: industryDefaults(''), setSettings: settings => set({ settings }) }))

export const useIndustry = () => useIndustryStore(state => state.settings)

/** Lädt die Vorgaben der angemeldeten Firma. */
export async function loadIndustry(): Promise<IndustrySettings> {
  const settings = readIndustry(await configValues.get(INDUSTRY_KEY))
  useIndustryStore.getState().setSettings(settings)
  return settings
}

export async function saveIndustry(settings: IndustrySettings): Promise<IndustrySettings> {
  const clean = readIndustry(settings)
  await configValues.set(INDUSTRY_KEY, clean)
  useIndustryStore.getState().setSettings(clean)
  return clean
}
