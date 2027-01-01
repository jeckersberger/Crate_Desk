import { createLeaseLocks } from './leaseLocks'
import { digest } from './sha'

/**
 * Im eigenen Netz läuft CrateDesk auch über http://. Dort fehlen im Browser einige Funktionen, die es sonst nur über
 * HTTPS oder localhost gibt. Dieses Modul muss als erstes geladen werden; über HTTPS ändert es nichts.
 */
const provide = (target: object, name: string, value: unknown) => {
  if (!(name in target) || (target as Record<string, unknown>)[name] === undefined) Object.defineProperty(target, name, { value, configurable: true })
}

function randomUUID() {
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  bytes[6] = (bytes[6] & 0x0f) | 0x40
  bytes[8] = (bytes[8] & 0x3f) | 0x80
  const hex = Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('')
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}

async function writeText(text: string) {
  const area = document.createElement('textarea'), before = document.activeElement
  area.value = text
  area.readOnly = true
  area.style.cssText = 'position:fixed;top:0;opacity:0'
  // In einem offenen Dialog nimmt nur der Dialog selbst den Cursor an.
  const place = before?.closest('dialog,[role="dialog"]') ?? document.body
  place.append(area)
  area.select()
  const copied = document.execCommand('copy')
  area.remove()
  if (before instanceof HTMLElement) before.focus()
  if (!copied) throw new Error('Kopieren ist in diesem Browser nicht möglich.')
}

if (!window.isSecureContext) {
  provide(crypto, 'randomUUID', randomUUID)
  provide(crypto, 'subtle', { digest: async (algorithm: string, data: ArrayBuffer | ArrayBufferView) => digest(algorithm, data) })
  provide(navigator, 'clipboard', { writeText })
  const locks = createLeaseLocks(() => window.localStorage)
  provide(navigator, 'locks', { request: locks.request })
  window.addEventListener('pagehide', locks.releaseAll)
}
