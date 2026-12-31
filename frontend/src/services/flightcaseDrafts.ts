import { record } from '../types/equipmentStock'
import { caseDate, caseText, parseCaseSnapshot, parseCaseObservation, verifyCaseSnapshot, type CaseSnapshot, type CaseObservation } from '../types/flightcases'
import { uuid } from './locationStock'
import { readFlightcaseLocal, saveFlightcaseLocal, type FlightcaseOwner } from './flightcaseStorage'
export interface CaseDraftRow { equipment_id: string; name: string; barcode: string; quantity: string }
export interface CaseDraft { saved_at: string; mode: 'template' | 'check'; snapshot: CaseSnapshot | null; name: string; barcode: string; description: string; rows: CaseDraftRow[]; observations: CaseObservation[]; notes: string }
export const draftSlot = (mode: CaseDraft['mode'], id: string) => `draft:${mode}:${id || 'new'}`
export function newCaseDraft(mode: CaseDraft['mode'], snapshot: CaseSnapshot | null): CaseDraft {
  return { saved_at: new Date().toISOString(), mode, snapshot, name: snapshot?.case.name || '', barcode: snapshot?.case.barcode || '', description: snapshot?.case.description || '', rows: snapshot?.items.map(i => ({ equipment_id: i.equipment_id, name: i.name, barcode: i.barcode, quantity: mode === 'check' ? '' : String(i.quantity) })) || [], observations: [], notes: '' }
}
export function parseCaseDraft(scope: FlightcaseOwner, value: unknown, mode: CaseDraft['mode'], id: string): CaseDraft {
  if (!record(value) || value.mode !== mode || !caseDate(value.saved_at) || !caseText(value.name, 1000) || !caseText(value.barcode, 1000) || !caseText(value.description, 8000) || !caseText(value.notes, 8000) || !Array.isArray(value.rows) || value.rows.length > 500 || !Array.isArray(value.observations) || value.observations.length > 1000) throw new Error('Lokaler Flightcase-Entwurf ist ungültig.')
  const snapshot = value.snapshot === null ? null : parseCaseSnapshot(value.snapshot, scope.tenantId!)
  if ((snapshot?.case.id || '') !== id || mode === 'check' && !snapshot) throw new Error('Lokaler Entwurf gehört zu einem anderen Flightcase.')
  if (value.rows.some(r => !record(r) || !uuid(r.equipment_id) || !caseText(r.name, 10000, true) || typeof r.barcode !== 'string' || typeof r.quantity !== 'string' || !/^\d{0,7}$/.test(r.quantity)) || new Set(value.rows.map(r => r.equipment_id)).size !== value.rows.length) throw new Error('Lokale Mengen sind ungültig.')
  if (mode === 'check' && snapshot?.items.some(i => !(value.rows as CaseDraftRow[]).some((r: CaseDraftRow) => r.equipment_id === i.equipment_id))) throw new Error('Lokaler Prüfung fehlen Sollpositionen.')
  if (mode === 'check' && snapshot && (value.name !== snapshot.case.name || value.barcode !== snapshot.case.barcode || value.description !== snapshot.case.description || snapshot.items.some(i => !(value.rows as CaseDraftRow[]).some(r => r.equipment_id === i.equipment_id && r.name === i.name && r.barcode === i.barcode)))) throw new Error('Lokale Artikelbezeichnungen passen nicht zur eingefrorenen Vorlage.')
  value.observations.forEach(parseCaseObservation)
  return { ...value, snapshot } as unknown as CaseDraft
}
export async function loadCaseDraft(scope: FlightcaseOwner, mode: CaseDraft['mode'], id: string) {
  const draft = readFlightcaseLocal(scope, draftSlot(mode, id), value => parseCaseDraft(scope, value, mode, id))
  if (draft?.snapshot) await verifyCaseSnapshot(draft.snapshot)
  return draft
}
export function saveCaseDraft(scope: FlightcaseOwner, draft: CaseDraft, initial = false) {
  const id = draft.snapshot?.case.id || ''
  const saved = readFlightcaseLocal(scope, draftSlot(draft.mode, id), v => parseCaseDraft(scope, v, draft.mode, id))
  if (initial ? saved !== null : !saved || saved.saved_at !== draft.saved_at) throw new Error('Dieser Entwurf wurde in einem anderen Fenster geändert oder bereits bestätigt. Entwurf schließen und erneut öffnen; andere Eingaben werden nicht überschrieben.')
  const next = { ...draft, saved_at: new Date(Math.max(Date.now(), Date.parse(draft.saved_at) + 1)).toISOString() }
  parseCaseDraft(scope, next, next.mode, id); saveFlightcaseLocal(scope, draftSlot(next.mode, id), next); return next
}


export const caseDraftFields = (draft: CaseDraft): Record<string, unknown> => draft.mode === 'check'
  ? { snapshot_sha256: draft.snapshot!.sha256, measurements: draft.rows.map(r => ({ equipment_id: r.equipment_id, quantity: r.quantity === '' ? null : Number(r.quantity) })), observations: draft.observations, notes: draft.notes }
  : { name: draft.name.trim(), barcode: draft.barcode.trim(), description: draft.description, items: draft.rows.map(r => ({ equipment_id: r.equipment_id, quantity: Number(r.quantity) })) }
