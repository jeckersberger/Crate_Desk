/** Eigene Angaben zu einem Gerät als einfache Zeilen; verschachtelte Werte aus anderen Quellen bleiben unverändert erhalten. */
export interface ExtraField { key: string; value: string }

const simple = (value: unknown) => typeof value === 'string' || typeof value === 'number' || typeof value === 'boolean'

export const extraFields = (stored: Record<string, unknown> | null | undefined): ExtraField[] =>
  Object.entries(stored ?? {}).filter(([, value]) => simple(value)).map(([key, value]) => ({ key, value: String(value) }))

/** Führt die Zeilen mit den nicht darstellbaren Werten zusammen; null heißt: keine eigenen Angaben. */
export function mergeExtraFields(rows: ExtraField[], stored: Record<string, unknown> | null | undefined): Record<string, unknown> | null {
  const result: Record<string, unknown> = Object.fromEntries(Object.entries(stored ?? {}).filter(([, value]) => !simple(value)))
  for (const { key, value } of rows) {
    const name = key.trim()
    if (!name && !value.trim()) continue
    if (!name) throw new Error('Weitere Angaben: Bitte zu jedem Wert eine Bezeichnung eingeben.')
    if (name in result) throw new Error(`Weitere Angaben: „${name}“ ist doppelt vorhanden.`)
    const before = stored?.[name]
    // Zahlen und Ja/Nein-Werte behalten ihre Art, solange der Text unverändert ist.
    result[name] = simple(before) && String(before) === value ? before : value.trim()
  }
  return Object.keys(result).length ? result : null
}
