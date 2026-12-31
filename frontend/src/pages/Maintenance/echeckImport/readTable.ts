import Papa from 'papaparse'
import { readWorkbook } from './xlsx'

export const MAX_FILE_BYTES = 10 * 1024 * 1024
export const MAX_ROWS = 5000

/** Prüfgeräte unter Windows schreiben oft noch keine UTF-8-Dateien. */
export function decode(bytes: ArrayBuffer): string {
  try { return new TextDecoder('utf-8', { fatal: true }).decode(bytes) } catch { return new TextDecoder('windows-1252').decode(bytes) }
}

/** Liest eine Tabelle aus CSV, Text oder Excel als reine Zeichenketten. Leerzeilen bleiben, damit die Zeilennummern stimmen. */
export async function readTable(file: File): Promise<string[][]> {
  if (file.size > MAX_FILE_BYTES) throw new Error('Die Datei ist zu groß. Erlaubt sind 10 MB.')
  const name = file.name.toLowerCase(), bytes = await file.arrayBuffer()
  if (name.endsWith('.xls')) throw new Error('Das alte Excel-Format .xls wird nicht unterstützt. Bitte in Excel als .xlsx oder CSV speichern.')
  if (!/\.(xlsx|csv|txt|tsv)$/.test(name)) throw new Error('Bitte eine CSV- oder Excel-Datei wählen.')
  const rows = name.endsWith('.xlsx') ? await readWorkbook(bytes) : Papa.parse<string[]>(decode(bytes)).data
  const cleaned = rows.map(row => row.map(cell => cell.replace(/^\uFEFF/, '').trim()))
  const filled = cleaned.filter(row => row.some(Boolean)).length
  if (filled < 2) throw new Error('In der Datei stehen keine Daten.')
  if (filled > MAX_ROWS + 20) throw new Error(`Die Datei hat zu viele Zeilen. Erlaubt sind ${MAX_ROWS}.`)
  return cleaned
}
