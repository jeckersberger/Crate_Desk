import DOMPurify from 'dompurify'

// Eigene Instanz, damit der Link-Haken nicht auf andere Seiten wirkt.
const purifier = DOMPurify(window)
purifier.addHook('afterSanitizeAttributes', node => {
  if (node.tagName !== 'A' && node.tagName !== 'AREA') return
  node.setAttribute('target', '_blank')
  node.setAttribute('rel', 'noopener noreferrer')
})

const FORBIDDEN = ['form', 'input', 'button', 'select', 'textarea', 'option', 'iframe', 'object', 'embed', 'audio', 'video', 'link', 'meta', 'base', 'svg', 'math']

const clean = (html: string) => purifier.sanitize(html, { FORBID_TAGS: FORBIDDEN, FORCE_BODY: true, ALLOW_DATA_ATTR: false })

export const hasRemoteContent = (html: string) =>
  /\b(?:src|srcset|background|poster)\s*=\s*["']?\s*(?:https?:)?\/\//i.test(html) || /url\(\s*(?:["']|&quot;)?\s*(?:https?:)?\/\//i.test(html)

/**
 * Vollständiges Dokument für den abgeschotteten Rahmen. Die Richtlinie im Dokument sperrt
 * alles, was nachgeladen würde; Bilder von fremden Servern erst nach ausdrücklicher Zustimmung.
 */
export function mailDocument(html: string, allowRemoteImages: boolean): string {
  const images = allowRemoteImages ? 'data: https: http:' : 'data:'
  return `<!doctype html><html lang="de"><head><meta charset="utf-8">`
    + `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src ${images}">`
    + `<meta name="referrer" content="no-referrer"><meta name="viewport" content="width=device-width">`
    + `<style>body{margin:16px;background:#fff;color:#1a1a1a;font:14px/1.5 sans-serif;overflow-wrap:anywhere}img{max-width:100%;height:auto}</style>`
    + `</head><body>${clean(html)}</body></html>`
}

/** Lesbarer Text einer HTML-Mail zum Zitieren. Geparste Dokumente laden und führen nichts aus. */
export function htmlAsText(html: string): string {
  const broken = clean(html).replace(/<br\s*\/?>/gi, '\n').replace(/<\/(?:p|div|tr|li|h[1-6]|blockquote)>/gi, '\n$&')
  const body = new DOMParser().parseFromString(broken, 'text/html').body
  body.querySelectorAll('style,title').forEach(node => node.remove())
  return (body.textContent ?? '').split('\n').map(line => line.replace(/\s+/g, ' ').trim()).join('\n').replace(/\n{3,}/g, '\n\n').trim()
}
