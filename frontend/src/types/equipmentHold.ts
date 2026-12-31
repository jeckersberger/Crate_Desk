/** Verleihsperre aus der Werkstatt: nicht bestandener E-Check oder offene Reparatur. */
export interface EquipmentHold { reference_id: string; source: 'echeck' | 'repair'; quantity: number; reason: string }

export const holdSources: Record<EquipmentHold['source'], string> = { echeck: 'E-Check nicht bestanden', repair: 'Reparatur offen' }

/** Liefert undefined, wenn die Angaben ungültig sind. Ältere Belege kennen noch keine Sperren. */
export function parseHolds(value: unknown): EquipmentHold[] | undefined {
  if (value == null) return []
  if (!Array.isArray(value)) return undefined
  const holds: EquipmentHold[] = []
  for (const row of value as unknown[]) {
    if (!row || typeof row !== 'object') return undefined
    const { reference_id, source, quantity, reason } = row as Record<string, unknown>
    if (typeof reference_id !== 'string' || source !== 'echeck' && source !== 'repair' || !Number.isSafeInteger(quantity) || Number(quantity) < 1 || typeof reason !== 'string') return undefined
    holds.push({ reference_id, source, quantity: Number(quantity), reason: reason.trim() || holdSources[source] })
  }
  return holds
}
