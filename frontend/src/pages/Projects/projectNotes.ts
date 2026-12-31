/**
 * Der Reiter „Kommunikation“ speichert seine Einträge als JSON-Liste im Notizfeld des Projekts.
 * Solche Einträge gehören nicht in ein Textfeld.
 */
export function isNoteJournal(notes: string | undefined): boolean {
  if (!notes?.trim().startsWith('[')) return false
  try {
    const entries: unknown = JSON.parse(notes)
    return Array.isArray(entries) && entries.every(entry => !!entry && typeof entry === 'object' && 'text' in entry)
  } catch {
    return false
  }
}
