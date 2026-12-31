/** Liest das erste Tabellenblatt einer .xlsx-Datei: ein ZIP-Archiv mit XML. */

const MAX_PART_BYTES = 60 * 1024 * 1024
const MAX_LINES = 100_000
const broken = () => new Error('Die Excel-Datei konnte nicht gelesen werden. Bitte als CSV speichern und erneut versuchen.')

interface Entry { method: number; size: number; offset: number }

function directory(view: DataView): Map<string, Entry> {
  let end = view.byteLength - 22
  while (end >= 0 && view.getUint32(end, true) !== 0x06054b50) end--
  if (end < 0) throw broken()
  const entries = new Map<string, Entry>(), names = new TextDecoder()
  let at = view.getUint32(end + 16, true)
  for (let left = view.getUint16(end + 10, true); left > 0; left--) {
    if (view.getUint32(at, true) !== 0x02014b50) throw broken()
    const name = view.getUint16(at + 28, true), extra = view.getUint16(at + 30, true), comment = view.getUint16(at + 32, true)
    entries.set(names.decode(new Uint8Array(view.buffer, at + 46, name)), { method: view.getUint16(at + 10, true), size: view.getUint32(at + 20, true), offset: view.getUint32(at + 42, true) })
    at += 46 + name + extra + comment
  }
  return entries
}

async function part(view: DataView, entry: Entry): Promise<Document> {
  const start = entry.offset + 30 + view.getUint16(entry.offset + 26, true) + view.getUint16(entry.offset + 28, true)
  const packed = new Uint8Array(view.buffer as ArrayBuffer, start, entry.size)
  let text: string
  if (entry.method === 0) text = new TextDecoder().decode(packed)
  else {
    // Die Größenangabe im Archiv kann falsch sein; gezählt wird, was wirklich herauskommt.
    const reader = new Blob([packed]).stream().pipeThrough(new DecompressionStream('deflate-raw')).getReader(), decoder = new TextDecoder()
    let total = 0
    text = ''
    for (;;) {
      const { done, value } = await reader.read()
      if (done) break
      if ((total += value.byteLength) > MAX_PART_BYTES) { await reader.cancel(); throw new Error('Die Excel-Datei ist zu groß.') }
      text += decoder.decode(value, { stream: true })
    }
  }
  const xml = new DOMParser().parseFromString(text, 'application/xml')
  if (xml.getElementsByTagName('parsererror').length) throw broken()
  return xml
}

const all = (node: Document | Element, name: string) => Array.from(node.getElementsByTagNameNS('*', name))
/** Text ohne Lautschrift-Zusätze. */
const textOf = (node: Element) => all(node, 't').filter(t => t.parentElement?.localName !== 'rPh').map(t => t.textContent ?? '').join('')

function column(reference: string): number {
  let index = 0
  for (const letter of reference.replace(/\d+$/, '')) index = index * 26 + letter.charCodeAt(0) - 64
  return index - 1
}

function firstSheet(book: Document, links: Document): string {
  const sheet = all(book, 'sheet').find(item => (item.getAttribute('state') ?? 'visible') === 'visible')
  const id = sheet && Array.from(sheet.attributes).find(item => item.localName === 'id' && item.name !== 'id')?.value
  const target = all(links, 'Relationship').find(item => item.getAttribute('Id') === id)?.getAttribute('Target')
  if (!target) throw broken()
  return target.startsWith('/') ? target.slice(1) : `xl/${target}`
}

export async function readWorkbook(bytes: ArrayBuffer): Promise<string[][]> {
  const view = new DataView(bytes)
  let entries: Map<string, Entry>
  try { entries = directory(view) } catch { throw broken() }
  const load = async (name: string) => { const entry = entries.get(name); return entry ? part(view, entry) : null }
  const [book, links, shared] = await Promise.all([load('xl/workbook.xml'), load('xl/_rels/workbook.xml.rels'), load('xl/sharedStrings.xml')])
  if (!book || !links) throw broken()
  const sheet = await load(firstSheet(book, links))
  if (!sheet) throw broken()
  const strings = shared ? all(shared, 'si').map(textOf) : []
  // Leere Zeilen fehlen in der Datei; sie zählen mit, damit die Zeilennummern stimmen.
  const rows: string[][] = []
  for (const row of all(sheet, 'row')) {
    const cells: string[] = [], line = Number(row.getAttribute('r')) || rows.length + 1
    all(row, 'c').forEach((cell, position) => {
      const reference = cell.getAttribute('r'), at = reference ? column(reference) : position
      if (at < 0 || at > 300) return
      const type = cell.getAttribute('t'), value = all(cell, 'v')[0]?.textContent ?? ''
      while (cells.length < at) cells.push('')
      cells[at] = type === 's' ? strings[Number(value)] ?? '' : type === 'inlineStr' ? textOf(cell) : type === 'e' ? '' : value
    })
    if (!cells.some(cell => cell.trim())) continue
    if (line > MAX_LINES) throw new Error('Die Excel-Tabelle hat zu viele Zeilen.')
    while (rows.length < line - 1) rows.push([])
    rows[line - 1] = cells
  }
  return rows
}
