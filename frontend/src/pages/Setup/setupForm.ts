import { INDUSTRY_PROFILES } from '../../config/industryProfiles'
import { MODULES } from '../../config/modules'
import type { SetupInput } from '../../services/setup'

export interface SetupForm {
  token: string
  industry: string
  companyName: string
  slug: string
  street: string
  zip: string
  city: string
  country: string
  managingDirector: string
  vatId: string
  tradeRegister: string
  firstName: string
  lastName: string
  email: string
  password: string
  passwordRepeat: string
  modules: string[]
}
export type FormErrors = Partial<Record<keyof SetupForm, string>>
export type StepType = 'token' | 'industry' | 'company' | 'admin' | 'modules' | 'confirm'
export interface StepProps { form: SetupForm; errors: FormErrors; change: (values: Partial<SetupForm>) => void }

export const STEPS: { type: StepType; label: string }[] = [
  { type: 'token', label: 'Setup-Token' },
  { type: 'industry', label: 'Branche' },
  { type: 'company', label: 'Firmenangaben' },
  { type: 'admin', label: 'Admin-Konto' },
  { type: 'modules', label: 'Module' },
  { type: 'confirm', label: 'Bestätigung' },
]

/** Allgemein empfohlene Module und die, die in der Branche gebraucht werden. */
export const modulesFor = (industry: string) => MODULES.filter(({ id, recommended }) => recommended || INDUSTRY_PROFILES[industry]?.modules.includes(id)).map(module => module.id)

export const INITIAL_FORM: SetupForm = {
  token: '', industry: 'event_tech', companyName: '', slug: '', street: '', zip: '', city: '', country: 'DE',
  managingDirector: '', vatId: '', tradeRegister: '', firstName: '', lastName: '', email: '', password: '', passwordRepeat: '',
  modules: modulesFor('event_tech'),
}

const TRANSLITERATION: Record<string, string> = { ä: 'ae', ö: 'oe', ü: 'ue', ß: 'ss' }

export function slugFor(companyName: string): string {
  return companyName.toLowerCase().replace(/[äöüß]/g, letter => TRANSLITERATION[letter]).replace(/[^a-z0-9]+/g, '-').slice(0, 100).replace(/^-+|-+$/g, '')
}

export const PASSWORD_RULES: { label: string; matches: (password: string) => boolean }[] = [
  { label: 'Mindestens 12 Zeichen', matches: password => password.length >= 12 },
  { label: 'Mindestens ein Großbuchstabe', matches: password => /[A-Z]/.test(password) },
  { label: 'Mindestens ein Kleinbuchstabe', matches: password => /[a-z]/.test(password) },
  { label: 'Mindestens eine Zahl', matches: password => /[0-9]/.test(password) },
  { label: 'Mindestens ein Sonderzeichen', matches: password => /[^A-Za-z0-9]/.test(password) },
]

export function validateStep(step: StepType, form: SetupForm): FormErrors {
  const errors: FormErrors = {}
  if (step === 'token' && !form.token.trim()) errors.token = 'Setup-Token ist erforderlich'
  if (step === 'company') {
    if (!form.companyName.trim()) errors.companyName = 'Firmenname ist erforderlich'
    if (!form.slug.trim()) errors.slug = 'Firmenkürzel ist erforderlich'
    else if (!/^[a-z0-9](?:[a-z0-9-]{0,98}[a-z0-9])?$/.test(form.slug)) errors.slug = 'Nur Kleinbuchstaben, Zahlen und Bindestriche, ohne Bindestrich am Rand'
  }
  if (step === 'admin') {
    if (!form.firstName.trim()) errors.firstName = 'Vorname ist erforderlich'
    if (!form.lastName.trim()) errors.lastName = 'Nachname ist erforderlich'
    if (!form.email.trim()) errors.email = 'E-Mail ist erforderlich'
    else if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(form.email.trim())) errors.email = 'Bitte geben Sie eine gültige E-Mail-Adresse ein'
    if (!PASSWORD_RULES.every(rule => rule.matches(form.password))) errors.password = 'Das Passwort erfüllt nicht alle Anforderungen'
    if (form.password !== form.passwordRepeat) errors.passwordRepeat = 'Passwörter stimmen nicht überein'
  }
  return errors
}

export function toSetupInput(form: SetupForm): SetupInput {
  return {
    token: form.token.trim(),
    company: { name: form.companyName.trim(), slug: form.slug },
    address: { street: form.street.trim(), zip: form.zip.trim(), city: form.city.trim(), country: form.country },
    details: { managing_director: form.managingDirector.trim(), vat_id: form.vatId.trim(), trade_register: form.tradeRegister.trim() },
    admin: { first_name: form.firstName.trim(), last_name: form.lastName.trim(), email: form.email.trim(), password: form.password },
    industry: form.industry,
    modules: form.modules,
  }
}
