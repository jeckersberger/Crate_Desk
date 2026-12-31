import type { AxiosResponse } from 'axios'

function dispositionName(header: string): string | null {
  const encoded = header.match(/filename\*=UTF-8''([^;]+)/i)
  if (encoded) {
    try { return decodeURIComponent(encoded[1]) } catch { /* use the plain name */ }
  }
  return header.match(/filename="([^"]+)"/i)?.[1] ?? header.match(/filename=([^;\s]+)/i)?.[1] ?? null
}

/** Saves a blob response under the name sent by the server. */
export function saveBlobResponse(response: AxiosResponse<Blob>, fallbackName: string): void {
  saveBlob(response.data, dispositionName(String(response.headers['content-disposition'] ?? '')) || fallbackName)
}

/** Saves text created in the browser. */
export function saveText(name: string, content: string, type = 'text/plain'): void {
  saveBlob(new Blob([content], { type: `${type};charset=utf-8` }), name)
}

function saveBlob(blob: Blob, name: string): void {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = name
  document.body.appendChild(link)
  link.click()
  link.remove()
  window.setTimeout(() => URL.revokeObjectURL(url), 1000)
}
