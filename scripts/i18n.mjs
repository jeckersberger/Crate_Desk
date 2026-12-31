// Pflegt die Sprachdateien der Oberfläche. Aufruf aus dem Ordner frontend:
//   node ../scripts/i18n.mjs            zeigt fehlende und nicht mehr benötigte Texte je Sprache
//   node ../scripts/i18n.mjs --missing  gibt die fehlenden Texte als JSON aus
//   node ../scripts/i18n.mjs --prune    entfernt nicht mehr benötigte Texte
import { readdirSync, readFileSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { pathToFileURL } from 'node:url'

const root = resolve(process.argv.slice(2).find(arg => !arg.startsWith('--')) ?? '.')
const { translateSource } = await import(pathToFileURL(join(root, 'config/i18n-source.mjs')).href)
const folder = join(root, 'src/i18n')
const read = name => JSON.parse(readFileSync(join(folder, name), 'utf8'))
const ignored = new Set(read('ignore.json'))

function* sources(directory) {
  for (const entry of readdirSync(directory, { withFileTypes: true })) {
    const path = join(directory, entry.name)
    if (path === folder) continue
    if (entry.isDirectory()) yield* sources(path)
    else if (/\.tsx?$/.test(entry.name) && !entry.name.endsWith('.d.ts')) yield path
  }
}

// Texte zwischen Tags sind immer sichtbar. Bei Zeichenketten im Code entscheidet, ob sie nach Sprache aussehen.
const technical = /^[a-z0-9_.:/#?&=%+*@{}()[\]|,;$^~<>!'"\\-]+$|^[A-Z0-9_:./{} -]+$|^(application|image|text|audio|video)\/|^(Content-|X-|If-|Bearer |M\d|var\(|rgba?\()|^\.?\/|https?:|^[a-z]+([A-Z][a-z]+)+$/
const spoken = key => !technical.test(key) && (/[äöüÄÖÜß„“…]/.test(key) || /^[A-Z][a-zé-]{2,}/.test(key) || /[a-zäöüß,.%·–)}] [A-Za-zÄÖÜäöüß]/.test(key) || /[a-z(] ?\{\d+\}/.test(key) && / /.test(key) || /^[A-ZÄÖÜ]+-[A-ZÄÖÜ][a-zäöü]/.test(key))

const used = new Map()
const catalogs = readdirSync(join(folder, 'catalog')).filter(name => name.endsWith('.json')).map(name => [name, read(`catalog/${name}`)])
const known = new Set(catalogs.flatMap(([, texts]) => Object.keys(texts)))
for (const path of sources(join(root, 'src'))) {
  const { keys } = translateSource(readFileSync(path, 'utf8'), path, (key, kind) => !ignored.has(key) && (known.has(key) || kind === 'jsx' || spoken(key)))
  for (const key of keys) if (!used.has(key)) used.set(key, path.slice(root.length + 1).replaceAll('\\', '/'))
}
const placeholders = text => (text.match(/\{\d+\}/g) ?? []).sort().join()
let failed = false
for (const [name, texts] of catalogs) {
  const missing = [...used].filter(([key]) => !texts[key])
  const unused = Object.keys(texts).filter(key => !used.has(key))
  const broken = Object.entries(texts).filter(([key, text]) => placeholders(key) !== placeholders(text)).map(([key]) => key)
  if (process.argv.includes('--missing')) { process.stdout.write(JSON.stringify(Object.fromEntries(missing), null, 1)); continue }
  if (process.argv.includes('--prune') && unused.length) {
    for (const key of unused) delete texts[key]
    writeFileSync(join(folder, 'catalog', name), JSON.stringify(Object.fromEntries(Object.entries(texts).sort(([a], [b]) => a < b ? -1 : 1)), null, 1) + '\n')
  }
  console.log(`${name}: ${used.size} Texte, ${missing.length} fehlen, ${unused.length} nicht mehr benötigt, ${broken.length} mit falschen Platzhaltern`)
  for (const [key, path] of missing.slice(0, 20)) console.log(`  fehlt: ${JSON.stringify(key)} (${path})`)
  for (const key of broken.slice(0, 20)) console.log(`  Platzhalter: ${JSON.stringify(key)}`)
  failed ||= missing.length > 0 || broken.length > 0
}
process.exitCode = failed && !process.argv.includes('--missing') ? 1 : 0
