/** Kopiert einen Text; falsch, wenn der Browser es nicht erlaubt (ohne HTTPS immer). */
export async function copyText(text: string): Promise<boolean> {
  try { await navigator.clipboard.writeText(text); return true } catch { return false }
}
