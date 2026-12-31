import { useState, type FormEvent } from 'react'
import axios from 'axios'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Modal } from '../../components/Modal/Modal'
import { wireError } from '../../services/moduleWire'
import { displayCalendarDate } from '../../services/projectReads'
import { projectCopies } from '../../services/projects'
import type { Project } from '../../types/project'
import { projectPeriodText } from '../../utils/berlinTime'
import type { CopyProjectInput, ProjectCreation } from '../../types/projectCreation'
import { CreationResult } from './CreationResult'
import '../../styles/modulePage.scss'

interface CopyProjectDialogProps { project: Project; onClose: () => void; onOpen: (projectId: string) => void }

/** Eine unbestätigte Kopie aus einer früheren Sitzung; beschädigte Einträge werden gemeldet. */
function storedCopy(projectId: string): { input: CopyProjectInput | null; problem: string } {
  try {
    return { input: projectCopies.pending(projectId)?.body as CopyProjectInput | undefined ?? null, problem: '' }
  } catch (error) {
    return { input: null, problem: wireError(error) }
  }
}

export function CopyProjectDialog({ project, onClose, onOpen }: CopyProjectDialogProps) {
  const client = useQueryClient()
  const [stored] = useState(() => storedCopy(project.id))
  const [input, setInput] = useState<CopyProjectInput>(stored.input ?? { name: `${project.name} (Kopie)`, start_date: project.start_date, include_material: true, include_packlists: true })
  // Eine Kopie ohne Antwort kann bereits begonnen haben. Dann wird nur noch derselbe Auftrag wiederholt.
  const [open, setOpen] = useState(!!stored.input)
  const [problem, setProblem] = useState(stored.problem)
  const [result, setResult] = useState<ProjectCreation | null>(null)

  const copy = useMutation({
    mutationFn: () => open ? projectCopies.retry(project.id) : projectCopies.create(project.id, { ...input, name: input.name.trim() }),
    onSuccess: async created => {
      setResult(created)
      setOpen(false)
      await Promise.all(['project-list', 'projects-calendar'].map(key => client.invalidateQueries({ queryKey: [key] })))
    },
    onError: error => {
      const pending = storedCopy(project.id)
      setOpen(!!pending.input)
      setProblem(axios.isAxiosError(error) && error.code === 'ECONNABORTED' ? 'Der Server hat nicht rechtzeitig geantwortet.' : wireError(error))
    },
  })
  const submit = (event: FormEvent) => {
    event.preventDefault()
    setProblem('')
    if (!open && !input.name.trim()) { setProblem('Bitte einen Namen für das neue Projekt angeben.'); return }
    if (!open && project.start_date && !input.start_date) { setProblem('Bitte einen neuen Beginn angeben.'); return }
    copy.mutate()
  }
  const discard = () => {
    projectCopies.discard(project.id)
    setOpen(false)
    setProblem('')
  }
  const close = copy.isPending ? () => undefined : onClose

  if (result) {
    return (
      <Modal isOpen onClose={close} title="Projekt kopiert" size="lg">
        <CreationResult result={result} />
        <div className="module-ui"><div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose}>Schließen</button>
          <button type="button" className="btn btn--primary" onClick={() => onOpen(result.project.id)}>Neues Projekt öffnen</button>
        </div></div>
      </Modal>
    )
  }
  const locked = open || copy.isPending
  return (
    <Modal isOpen onClose={close} title="Projekt kopieren" size="lg">
      <form className="module-ui" onSubmit={submit} noValidate>
        {problem && <div className="module-alert" role="alert">{problem}</div>}
        {open && <p role="status">Eine Kopie wurde gesendet, aber noch nicht bestätigt. „Erneut senden“ setzt genau diesen Auftrag fort und legt kein zweites Projekt an. Vor dem Aufgeben bitte in der Projektliste prüfen, ob die Kopie schon besteht.</p>}
        <div>
          <Input id="copy-name" label="Name des neuen Projekts *" maxLength={255} disabled={locked} value={input.name} onChange={event => setInput({ ...input, name: event.target.value })} />
          {project.start_date
            ? <Input id="copy-start" type="date" label="Neuer Beginn *" disabled={locked} value={input.start_date} onChange={event => setInput({ ...input, start_date: event.target.value })}
                helperText={`Bisher ${project.end_date ? projectPeriodText(project, ' bis ') : displayCalendarDate(project.start_date)}. Alle Termine verschieben sich um dieselbe Zahl von Tagen, Uhrzeiten bleiben gleich.`} />
            : <p className="module-hint">Dieses Projekt hat keinen Beginn. Die Kopie wird ohne Terminverschiebung angelegt.</p>}
          <label><input type="checkbox" disabled={locked} checked={input.include_material} onChange={event => setInput({ ...input, include_material: event.target.checked, include_packlists: event.target.checked && input.include_packlists })} /> Materialbedarf übernehmen und Verfügbarkeit neu prüfen</label>
          <br />
          <label><input type="checkbox" disabled={locked || !input.include_material} checked={input.include_packlists} onChange={event => setInput({ ...input, include_packlists: event.target.checked })} /> Packlisten übernehmen</label>
          <p className="module-hint">Nicht verfügbares Material wird nicht überbucht, sondern als offener Bedarf mit Fehlmenge angelegt. Crew, Dokumente und Rechnungen werden nicht kopiert.</p>
        </div>
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" disabled={copy.isPending} onClick={onClose}>Abbrechen</button>
          {open && <button type="button" className="btn btn--secondary" disabled={copy.isPending} onClick={discard}>Auftrag aufgeben</button>}
          <button type="submit" className="btn btn--primary" disabled={copy.isPending || !!stored.problem}>{copy.isPending ? 'Verfügbarkeit wird geprüft…' : open ? 'Erneut senden' : 'Projekt kopieren'}</button>
        </div>
      </form>
    </Modal>
  )
}
