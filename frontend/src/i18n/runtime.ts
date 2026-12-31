import { createElement, Fragment, type ReactNode } from 'react'
import { readTerms, wording, type Terms } from './terms'

export interface Language { code: string; name: string }

// Eine neue Sprache: catalog/<Kürzel>.json anlegen und hier mit ihrem eigenen Namen eintragen.
export const LANGUAGES: Language[] = [{ code: 'de', name: 'Deutsch' }, { code: 'en', name: 'English' }]

const STORAGE_KEY = 'cratedesk_language'
const TERMS_KEY = 'cratedesk_terms'
const catalogs = import.meta.glob<Record<string, string>>('./catalog/*.json', { import: 'default' })

let texts: Record<string, string> = {}
let active = 'de'
let reword: ReturnType<typeof wording> = null
const reworded = new Map<string, string>()

export const language = () => active
export const isLanguage = (code: unknown): code is string => LANGUAGES.some(entry => entry.code === code)

export function storedLanguage(): string {
  try {
    const stored = localStorage.getItem(STORAGE_KEY)
    return isLanguage(stored) ? stored : 'de'
  } catch { return 'de' }
}

/** true, wenn hier noch niemand eine Sprache gewählt hat. */
export function noLanguageChosen(): boolean {
  try { return !isLanguage(localStorage.getItem(STORAGE_KEY)) } catch { return false }
}

/** Merkt die Sprache; true, wenn die Seite dafür neu geladen werden muss. */
export function rememberLanguage(code: string): boolean {
  if (!isLanguage(code)) return false
  try { localStorage.setItem(STORAGE_KEY, code) } catch { return false }
  return code !== active
}

function storedTerms(): Terms {
  try { return readTerms(JSON.parse(localStorage.getItem(TERMS_KEY) ?? 'null')) } catch { return readTerms(null) }
}

/** Merkt die Begriffe der Firma; true, wenn die Seite dafür neu geladen werden muss. */
export function rememberTerms(terms: Terms): boolean {
  if (JSON.stringify(storedTerms()) === JSON.stringify(readTerms(terms))) return false
  try { localStorage.setItem(TERMS_KEY, JSON.stringify(readTerms(terms))) } catch { return false }
  return true
}

/** Muss vor dem Laden der Seiten laufen, weil viele Texte schon beim Laden der Dateien gelesen werden. */
export async function loadLanguage(): Promise<void> {
  const code = storedLanguage()
  const load = catalogs[`./catalog/${code}.json`]
  if (code !== 'de' && load) {
    try { texts = await load(); active = code } catch { texts = {}; active = 'de' }
  }
  reword = wording(storedTerms(), active)
  document.documentElement.lang = active
}

const PLACEHOLDER = /\{(\d+)\}/

/** Der Text in der gewählten Sprache und mit den Begriffen der Firma. */
export function translated(key: string): string {
  const text = texts[key] || key
  if (!reword) return text
  let own = reworded.get(key)
  if (own === undefined) reworded.set(key, own = reword(text))
  return own
}

/** Wird beim Bauen eingesetzt, siehe config/i18n-source.mjs. */
export function __t(key: string, ...values: unknown[]): string {
  const text = translated(key)
  return values.length ? text.split(PLACEHOLDER).map((part, i) => i % 2 ? String(values[Number(part)]) : part).join('') : text
}

/** Der deutsche Ausgangstext, etwa um übersetzte Vorschläge mit schon Gespeichertem zu vergleichen. */
export const original = (text: string): string => Object.keys(texts).find(key => texts[key] === text) ?? text

/** Für Datumsangaben mit ausgeschriebenem Monat oder Wochentag; Zahlen und kurze Daten bleiben überall gleich. */
export const dateWords = () => active === 'de' ? 'de-DE' : active === 'en' ? 'en-GB' : active

export function __rich(key: string, ...nodes: ReactNode[]): ReactNode {
  const parts = translated(key).split(PLACEHOLDER).map((part, i) => i % 2 ? nodes[Number(part)] : part)
  return createElement(Fragment, null, ...parts)
}
