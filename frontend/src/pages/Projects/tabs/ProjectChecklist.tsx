import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { canManageStock } from '../../../services/equipmentStock'
import { isConflict, wireError } from '../../../services/moduleWire'
import { projectChecklists } from '../../../services/projects'
import { useAuthStore } from '../../../stores/authStore'
import type { ProjectChecklistItem } from '../../../types/projectCreation'
import './ProjectChecklist.scss'

const maxItems = 200
const templates: { name: string; items: string[] }[] = [
  { name: 'PA-Check vor Veranstaltung', items: ['Alle Lautsprecher angeschlossen', 'Mischpult-Kanäle getestet', 'Monitoring funktioniert', 'Stromversorgung geprüft (FI-Schalter!)', 'Notausschalter zugänglich', 'Verkabelung auf Stolperfallen geprüft'] },
  { name: 'Licht-Check', items: ['Alle Moving Heads reagieren auf DMX', 'Sicherungsseile an allen Scheinwerfern', 'Hazer/Nebelmaschine befüllt', 'DMX-Adressen korrekt', 'Backup-Lampen vorhanden'] },
  { name: 'Rücknahme-Checkliste', items: ['Alle Geräte vollzählig', 'Kabel aufgerollt', 'Cases geschlossen und verriegelt', 'Schäden dokumentiert (Fotos!)', 'Reinigung durchgeführt', 'Lagerplatz zugewiesen'] },
]

const localKey = (projectId: string) => `checklist_project-${projectId}`
/** Frühere Versionen haben die Liste nur im Browser gespeichert. */
function localItems(projectId: string): ProjectChecklistItem[] {
  try {
    const stored: unknown = JSON.parse(localStorage.getItem(localKey(projectId)) ?? '[]')
    return Array.isArray(stored) ? stored.flatMap(item => item && typeof item.text === 'string' && item.text.trim() ? [{ text: item.text.trim(), done: item.checked === true }] : []) : []
  } catch {
    return []
  }
}

/** Gemeinsame Checkliste des Projekts; jede Änderung wird sofort gespeichert. */
export function ProjectChecklist({ projectId }: { projectId: string }) {
  const client = useQueryClient()
  const session = useAuthStore(state => state.sessionId)
  const canEdit = canManageStock(useAuthStore(state => state.token))
  const key = ['project-checklist', session, projectId]
  const [text, setText] = useState('')
  const [local, setLocal] = useState(() => localItems(projectId))
  const [problem, setProblem] = useState('')
  const list = useQuery({ queryKey: key, queryFn: () => projectChecklists.load(projectId) })
  const save = useMutation({
    mutationFn: (items: ProjectChecklistItem[]) => projectChecklists.save(projectId, list.data!.revision, items),
    onMutate: () => setProblem(''),
    onSuccess: saved => client.setQueryData(key, saved),
    onError: async error => {
      setProblem(isConflict(error) ? 'Die Checkliste wurde inzwischen geändert. Der aktuelle Stand wurde geladen; bitte die Änderung wiederholen.' : wireError(error))
      // Auch nach einer verlorenen Antwort zählt nur der Stand des Servers.
      await client.invalidateQueries({ queryKey: key })
    },
  })
  const discardLocal = () => { localStorage.removeItem(localKey(projectId)); setLocal([]) }

  if (list.isPending) return <p role="status">Checkliste wird geladen…</p>
  if (list.error) return <p role="alert">{wireError(list.error)} <button type="button" className="btn btn--secondary btn--sm" onClick={() => void list.refetch()}>Erneut laden</button></p>
  const { items } = list.data, done = items.filter(item => item.done).length
  const busy = save.isPending || list.isFetching
  const append = (more: ProjectChecklistItem[], after?: () => void) => {
    const known = new Set(items.map(item => item.text)), added = more.filter(item => !known.has(item.text))
    if (items.length + added.length > maxItems) { setProblem(`Die Checkliste fasst höchstens ${maxItems} Punkte.`); return }
    if (added.length === 0) { after?.(); return }
    save.mutate([...items, ...added], { onSuccess: after })
  }
  const add = (event: FormEvent) => {
    event.preventDefault()
    if (text.trim()) append([{ text: text.trim(), done: false }], () => setText(''))
  }

  return (
    <div className="checklist">
      {problem && <p role="alert">{problem}</p>}
      {canEdit && local.length > 0 && (
        <div role="status">
          <p>In diesem Browser liegt noch eine Checkliste mit {local.length} Punkten, die sonst niemand sieht.</p>
          <button type="button" className="btn btn--primary btn--sm" disabled={busy} onClick={() => append(local, discardLocal)}>In das Projekt übernehmen</button>{' '}
          <button type="button" className="btn btn--secondary btn--sm" disabled={busy} onClick={discardLocal}>Verwerfen</button>
        </div>
      )}
      {canEdit && (
        <div className="checklist__header">
          <select className="checklist__select" aria-label="Vorlage hinzufügen" value="" disabled={busy}
            onChange={event => { const template = templates.find(item => item.name === event.target.value); if (template) append(template.items.map(item => ({ text: item, done: false }))) }}>
            <option value="">Vorlage hinzufügen…</option>
            {templates.map(template => <option key={template.name} value={template.name}>{template.name}</option>)}
          </select>
          {done > 0 && <button type="button" className="checklist__clear-btn" disabled={busy} onClick={() => save.mutate(items.filter(item => !item.done))}>Erledigte entfernen</button>}
        </div>
      )}
      {items.length > 0 && (
        <div className="checklist__progress">
          <div className="checklist__progress-bar"><div className="checklist__progress-fill" style={{ width: `${Math.round(done / items.length * 100)}%` }} /></div>
          <span className="checklist__progress-text">{done}/{items.length} erledigt</span>
        </div>
      )}
      {items.length === 0 ? <p className="checklist__empty">Noch keine Punkte.</p> : (
        <div className="checklist__items">
          {items.map((item, index) => (
            <div key={`${index}-${item.text}`} className={`checklist__item ${item.done ? 'checklist__item--checked' : ''}`}>
              <label>
                <input type="checkbox" className="checklist__checkbox" checked={item.done} disabled={!canEdit || busy}
                  onChange={() => save.mutate(items.map((other, position) => position === index ? { ...other, done: !other.done } : other))} />{' '}
                <span className="checklist__item-text">{item.text}</span>
              </label>
              {canEdit && <button type="button" className="checklist__clear-btn" aria-label={`${item.text} entfernen`} disabled={busy} onClick={() => save.mutate(items.filter((_, position) => position !== index))}>Entfernen</button>}
            </div>
          ))}
        </div>
      )}
      {canEdit && (
        <form className="checklist__header" onSubmit={add}>
          <input className="form-input" aria-label="Neuer Punkt" maxLength={300} placeholder="Neuer Punkt" value={text} onChange={event => setText(event.target.value)} />
          <button type="submit" className="btn btn--secondary" disabled={busy || !text.trim()}>Hinzufügen</button>
        </form>
      )}
    </div>
  )
}
