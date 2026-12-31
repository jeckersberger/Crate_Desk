// Findet die deutschen Oberflächentexte im Quellcode und ersetzt sie beim Bauen durch Aufrufe der
// Übersetzung. Im Code steht deshalb weiterhin einfach deutscher Text; eine Sprache ist eine Datei
// in src/i18n/catalog mit dem deutschen Text als Schlüssel.
import ts from 'typescript'

export const RUNTIME = '/src/i18n/runtime'
/** Steht dieser Hinweis in den ersten Zeilen einer Datei, bleibt sie deutsch (z. B. Texte für Belege). */
const SKIP = /^\s*\/\/ i18n: aus\b/m
/** Übersetzt wird, was Wörter oder deutsche Anführungszeichen enthält. */
const LETTERS = /[A-Za-zÄÖÜäöüß]{2}|[„“]/
const ENTITIES = { nbsp: '\u00a0', amp: '&', lt: '<', gt: '>', quot: '"', ldquo: '“', rdquo: '”', bdquo: '„', larr: '←', rarr: '→', middot: '·', ndash: '–', mdash: '—', hellip: '…', times: '×' }

const decode = (text, where) => text.replace(/&(#x?[0-9a-fA-F]+|[a-zA-Z]+);/g, (whole, name) => {
  if (name[0] === '#') return String.fromCodePoint(name[1] === 'x' ? parseInt(name.slice(2), 16) : Number(name.slice(1)))
  if (!(name in ENTITIES)) throw new Error(`Unbekanntes Zeichen ${whole} in ${where}`)
  return ENTITIES[name]
})

// Nicht übersetzbare Stellen: technische Attribute und reine Typangaben.
const TECHNICAL = new Set(['className', 'id', 'htmlFor', 'name', 'type', 'key', 'to', 'href', 'src', 'role', 'rel', 'target', 'autoComplete', 'inputMode', 'd', 'viewBox', 'fill', 'stroke', 'size', 'variant', 'form', 'method', 'pattern', 'accept'])
const technicalAttribute = node => ts.isJsxAttribute(node) && (TECHNICAL.has(node.name.getText()) || /^(data-|aria-(describedby|labelledby|controls|live|haspopup|current|sort|autocomplete|activedescendant|owns))/.test(node.name.getText()))

/**
 * Geht alle Texte einer Datei durch. `wanted(key, kind)` entscheidet, ob ein Text ersetzt wird.
 * Liefert den neuen Quelltext und die ersetzten Schlüssel; Zeilennummern bleiben erhalten.
 */
export function translateSource(source, fileName, wanted) {
  source = source.replace(/\r\n/g, '\n') // unter Windows ausgecheckte Dateien liefern dieselben Schlüssel
  if (SKIP.test(source.slice(0, 400))) return { code: source, keys: [] }
  const file = ts.createSourceFile(fileName, source, ts.ScriptTarget.Latest, true, fileName.endsWith('x') ? ts.ScriptKind.TSX : ts.ScriptKind.TS)
  const keys = []

  const lines = text => '\n'.repeat((text.match(/\n/g) ?? []).length)
  const use = key => { keys.push(key); return JSON.stringify(key) }
  const split = text => /^(\s*)([\s\S]*?)(\s*)$/.exec(text).slice(1)
  const wrapped = (text, kind, args = []) => {
    const [before, core, after] = split(text)
    if (!LETTERS.test(core.replace(/\{\d+\}/g, '')) || !wanted(core, kind)) return null
    const call = `__t(${[use(core), ...args].join(', ')})`
    return before || after ? `(${before ? JSON.stringify(before) + ' + ' : ''}${call}${after ? ' + ' + JSON.stringify(after) : ''})` : call
  }

  // Text zwischen den Tags: zusammenhängende Sätze werden samt eingestreuter Werte ein Schlüssel.
  const children = parent => {
    const list = [...parent.children]
    const texts = list.map(child => ts.isJsxText(child) ? decode(child.text, fileName) : '')
    const spoken = list.flatMap((_, i) => LETTERS.test(texts[i]) ? [i] : [])
    const plain = () => list.map(print).join('')
    if (spoken.length === 0) return plain()
    const first = spoken[0], last = spoken[spoken.length - 1]
    const blank = i => ts.isJsxExpression(list[i]) && !list[i].expression
    const args = []
    let key = ''
    for (let i = first; i <= last; i++) {
      if (ts.isJsxText(list[i])) key += normalizeJsx(texts[i])
      else if (!blank(i)) { key += `{${args.length}}`; args.push(i) }
    }
    key = key.trim()
    if (!wanted(key, 'jsx')) {
      // Kein gemeinsamer Satz (oder nicht gewünscht): die Teile einzeln versuchen.
      return list.map((child, i) => {
        const text = ts.isJsxText(child) && normalizeJsx(texts[i]).trim()
        if (!text || !LETTERS.test(text) || !wanted(text, 'jsx-part')) return print(child)
        const [before, core, after] = split(child.getFullText())
        return `${before}{__t(${use(text)})}${lines(core)}${after}`
      }).join('')
    }
    const [before] = split(list[first].getFullText()), after = split(list[last].getFullText())[2]
    const nodes = args.map(i => ts.isJsxExpression(list[i]) ? print(list[i].expression) : print(list[i]))
    const original = source.slice(list[first].getFullStart(), list[last].getEnd())
    const body = args.length ? `{__rich(${[use(key), ...nodes].join(', ')})}` : `{__t(${use(key)})}`
    const missing = (original.trim().match(/\n/g) ?? []).length - (body.match(/\n/g) ?? []).length
    return list.slice(0, first).map(print).join('') + before + body.slice(0, -1) + '\n'.repeat(Math.max(0, missing)) + '}' + after + list.slice(last + 1).map(print).join('')
  }

  const replaced = node => {
    if (ts.isJsxElement(node)) return print(node.openingElement) + children(node) + print(node.closingElement)
    if (ts.isJsxFragment(node)) return print(node.openingFragment) + children(node) + print(node.closingFragment)
    if (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)) {
      const attribute = ts.isJsxAttribute(node.parent)
      const call = wrapped(node.text, attribute ? 'attribute' : 'string')
      return call && head(node) + (attribute ? `{${call}}` : call) + lines(node.getText())
    }
    if (ts.isTemplateExpression(node) && !ts.isTaggedTemplateExpression(node.parent)) {
      const text = node.head.text + node.templateSpans.map((span, i) => `{${i}}${span.literal.text}`).join('')
      const call = wrapped(text, 'template', node.templateSpans.map(span => print(span.expression)))
      return call && head(node) + pad(call, node)
    }
    return null
  }
  const pad = (call, node) => call + '\n'.repeat(Math.max(0, lines(node.getText()).length - lines(call).length))
  const head = node => source.slice(node.getFullStart(), node.getStart())
  const untouched = node => ts.isImportDeclaration(node) || ts.isExportDeclaration(node) || ts.isTypeNode(node) || ts.isInterfaceDeclaration(node) || ts.isTypeAliasDeclaration(node) ||
    technicalAttribute(node) || (ts.isStringLiteral(node) && ((ts.isPropertyAssignment(node.parent) && node.parent.name === node) || ts.isElementAccessExpression(node.parent) || ts.isPropertySignature(node.parent)))
  function print(node) {
    if (untouched(node)) return node.getFullText()
    const done = replaced(node)
    if (done !== null) return done
    let at = node.getFullStart(), result = ''
    ts.forEachChild(node, child => {
      if (child.getFullStart() < at) return
      result += source.slice(at, child.getFullStart()) + print(child)
      at = child.getEnd()
    })
    return result + source.slice(at, node.getEnd())
  }
  const body = print(file)
  const code = keys.length ? `import { __t, __rich } from '${RUNTIME}'; ${body}` : source
  return { code, keys }
}

/** Leerraum wie in JSX: Zeilenumbrüche samt Einrückung zählen nicht. */
function normalizeJsx(text) {
  const parts = text.split('\n')
  return parts.map((line, i) => {
    let part = line.replace(/\t/g, ' ')
    if (i > 0) part = part.replace(/^ +/, '')
    if (i < parts.length - 1) part = part.replace(/ +$/, '')
    return part
  }).filter(Boolean).join(' ')
}
