const currency = new Intl.NumberFormat('de-DE', { style: 'currency', currency: 'EUR' })
const decimal = new Intl.NumberFormat('de-DE', { maximumFractionDigits: 3 })

export const formatCents = (cents: number) => currency.format(cents / 100)
export const formatKm = (km: number | null) => km === null ? 'Nicht erfasst' : `${decimal.format(km)} km`
export const formatKg = (kg: number | null) => kg === null ? 'unbekannt' : `${decimal.format(kg)} kg`
export const formatM3 = (m3: number | null) => m3 === null ? 'unbekannt' : `${decimal.format(m3)} m³`
/** Fahrzeit auf fünf Minuten gerundet; genauer ist keine Schätzung. */
export function formatMinutes(minutes: number): string {
  const rounded = Math.max(5, Math.round(minutes / 5) * 5), hours = Math.floor(rounded / 60), rest = rounded % 60
  return hours ? `${hours} Std.${rest ? ` ${rest} Min.` : ''}` : `${rest} Min.`
}
export const formatDateTime = (iso: string | null) =>
  iso ? new Date(iso).toLocaleString('de-DE', { dateStyle: 'medium', timeStyle: 'short' }) : 'Offen'

/** Leeres Feld bedeutet "nicht angegeben". Den gültigen Bereich prüft das Eingabefeld selbst. */
export function parseNumber(value: string): number | null {
  const number = Number(value.trim().replace(',', '.'))
  return value.trim() && Number.isFinite(number) ? number : null
}
export const numberInput = (value: number | null) => value === null ? '' : String(value)
