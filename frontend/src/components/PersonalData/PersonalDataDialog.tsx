import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { collectDisclosure, type Disclosure } from '../../services/disclosure'
import { disclosureHtml, disclosureJson, disclosureName } from '../../services/disclosureFile'
import { saveText } from '../../services/download'
import { wireError } from '../../services/moduleWire'
import { personalDataApi, sameName, type AnonymizationPreview, type PersonalDataTarget } from '../../services/personalData'
import { toast } from '../../utils/toasts'
import { Modal } from '../Modal/Modal'
import '../../styles/modulePage.scss'
import './PersonalData.scss'

const SUBJECT: Record<PersonalDataTarget['kind'], string> = { customer: 'dieses Kunden', contact: 'dieser Person', user: 'dieses Benutzers' }

interface Props {
  target: PersonalDataTarget
  /** Grund, aus dem das Entfernen gerade nicht angeboten wird. */
  blocked?: string
  onClose: () => void
  onAnonymized?: () => void
}

/** Auskunft und endgültiges Entfernen der Personendaten; nur für Administratoren. */
export function PersonalDataDialog({ target, blocked, onClose, onAnonymized }: Props) {
  const [busy, setBusy] = useState(false)
  return (
    <Modal isOpen onClose={busy ? () => undefined : onClose} title="Datenschutz">
      <div className="module-ui personal-data">
        <p><strong>{target.name}</strong></p>
        <DisclosurePart target={target} />
        <section aria-label="Personendaten entfernen">
          <h3>Personendaten entfernen</h3>
          {blocked ? <p className="module-hint">{blocked}</p> : <AnonymizePart target={target} onBusy={setBusy} onDone={() => { onClose(); onAnonymized?.() }} />}
        </section>
      </div>
    </Modal>
  )
}

function DisclosurePart({ target }: { target: PersonalDataTarget }) {
  const collect = useMutation({ mutationFn: () => collectDisclosure(target) })
  return (
    <section aria-label="Auskunft">
      <h3>Auskunft</h3>
      <p className="module-hint">Stellt zusammen, was CrateDesk über die Person gespeichert hat, wenn sie danach fragt. Der Abruf wird im Protokoll vermerkt.</p>
      {collect.data ? <DisclosureResult data={collect.data} /> : (
        <button type="button" className="btn btn--secondary" onClick={() => collect.mutate()} disabled={collect.isPending}>{collect.isPending ? 'Wird zusammengestellt…' : 'Auskunft zusammenstellen'}</button>
      )}
      {collect.error && <p className="module-alert" role="alert">Die Auskunft wurde nicht erstellt. {wireError(collect.error)}</p>}
    </section>
  )
}

function DisclosureResult({ data }: { data: Disclosure }) {
  const gaps = data.sections.filter(section => section.missing)
  return (
    <>
      {gaps.length > 0 && (
        <div className="module-alert" role="alert">
          <strong>Die Auskunft ist unvollständig.</strong>
          <ul>{gaps.map(section => <li key={section.title}>{section.title}: {section.missing}</li>)}</ul>
        </div>
      )}
      <ul className="personal-data__found" aria-label="Gefundene Angaben">
        {data.sections.map(section => <li key={section.title}>{section.title}: {section.rows.length}</li>)}
      </ul>
      <details>
        <summary>Was nicht in der Datei steht</summary>
        <ul>{data.notIncluded.map(item => <li key={item}>{item}</li>)}</ul>
      </details>
      <p className="module-hint">Bitte vor der Weitergabe prüfen, ob Angaben über andere Personen enthalten sind, zum Beispiel in Notizen.</p>
      <div className="module-actions">
        <button type="button" className="btn btn--primary" onClick={() => saveText(disclosureName(data, 'html'), disclosureHtml(data), 'text/html')}>Lesbare Fassung herunterladen</button>
        <button type="button" className="btn btn--secondary" onClick={() => saveText(disclosureName(data, 'json'), disclosureJson(data), 'application/json')}>Daten als JSON</button>
      </div>
    </>
  )
}

function AnonymizePart({ target, onBusy, onDone }: { target: PersonalDataTarget; onBusy: (busy: boolean) => void; onDone: () => void }) {
  const client = useQueryClient()
  const [typed, setTyped] = useState('')
  const preview = useMutation({ mutationFn: () => personalDataApi.preview(target) })
  const anonymize = useMutation({
    mutationFn: () => personalDataApi.anonymize(target, typed),
    onMutate: () => onBusy(true),
    onSettled: () => onBusy(false),
    // Namen stecken in vielen Listen; danach lädt jede Ansicht neu.
    onSuccess: () => { void client.invalidateQueries(); toast.success('Personendaten entfernt'); onDone() },
  })
  if (!preview.data) return (
    <>
      <p className="module-hint">Macht die Angaben {SUBJECT[target.kind]} unkenntlich. Vorher sehen Sie, was entfernt wird und was bleibt.</p>
      <button type="button" className="btn btn--secondary" onClick={() => preview.mutate()} disabled={preview.isPending}>{preview.isPending ? 'Wird geprüft…' : 'Prüfen, was entfernt wird'}</button>
      {preview.error && <p className="module-alert" role="alert">{wireError(preview.error)}</p>}
    </>
  )
  if (preview.data.open.length > 0) return (
    <>
      <div className="module-alert" role="alert">
        <strong>Noch nicht möglich. Bitte zuerst abschließen:</strong>
        <ul>{preview.data.open.map(item => <li key={item.id}>{item.label}<small>{item.reason}</small></li>)}</ul>
      </div>
      <button type="button" className="btn btn--secondary" onClick={() => preview.mutate()} disabled={preview.isPending}>Erneut prüfen</button>
    </>
  )
  return (
    <form onSubmit={event => { event.preventDefault(); anonymize.mutate() }}>
      <PreviewLists preview={preview.data} />
      <p><strong>Das lässt sich nicht rückgängig machen.</strong></p>
      <div className="form-group">
        <label className="form-label" htmlFor="personal-data-name">Zur Bestätigung bitte „{target.name}“ eintippen</label>
        <input id="personal-data-name" className="form-input" autoComplete="off" value={typed} disabled={anonymize.isPending} onChange={event => { anonymize.reset(); setTyped(event.target.value) }} />
      </div>
      {anonymize.error && <p className="module-alert" role="alert">Nicht entfernt. {wireError(anonymize.error)}</p>}
      <div className="module-actions">
        <button type="submit" className="btn btn--danger" disabled={anonymize.isPending || !sameName(typed, target.name)}>{anonymize.isPending ? 'Wird entfernt…' : 'Endgültig entfernen'}</button>
      </div>
    </form>
  )
}

function PreviewLists({ preview }: { preview: AnonymizationPreview }) {
  return (
    <>
      <div><h4>Wird entfernt</h4><ul>{preview.removes.map(item => <li key={item}>{item}</li>)}</ul></div>
      <div><h4>Bleibt gespeichert</h4><ul>{preview.keeps.map(item => <li key={item}>{item}</li>)}</ul></div>
    </>
  )
}
