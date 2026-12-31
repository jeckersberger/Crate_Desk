import { useState } from 'react'
import { MAX_ATTACHMENTS, MAX_ATTACHMENT_BYTES, formatFileSize } from '../../services/mail'
import type { MailAttachment } from '../../types/mail'

interface AttachmentFieldProps {
  kept: MailAttachment[]
  files: File[]
  disabled: boolean
  onChange: (kept: MailAttachment[], files: File[]) => void
}

export function AttachmentField({ kept, files, disabled, onChange }: AttachmentFieldProps) {
  const [error, setError] = useState('')
  const used = kept.reduce((sum, file) => sum + file.size_bytes, 0) + files.reduce((sum, file) => sum + file.size, 0)

  const add = (chosen: File[]) => {
    const size = chosen.reduce((sum, file) => sum + file.size, used)
    const problem = chosen.some(file => file.size === 0) ? 'Leere Dateien und Ordner können nicht angehängt werden.'
      : kept.length + files.length + chosen.length > MAX_ATTACHMENTS ? `Höchstens ${MAX_ATTACHMENTS} Anhänge sind möglich.`
        : size > MAX_ATTACHMENT_BYTES ? `Alle Anhänge zusammen dürfen höchstens ${formatFileSize(MAX_ATTACHMENT_BYTES)} groß sein.` : ''
    setError(problem)
    if (!problem && chosen.length) onChange(kept, [...files, ...chosen])
  }

  return (
    <div className="mail-attach" onDragOver={event => event.preventDefault()} onDrop={event => { event.preventDefault(); if (!disabled) add([...event.dataTransfer.files]) }}>
      <label htmlFor="mail-files" className="form-label">Anhänge</label>
      <input id="mail-files" type="file" multiple disabled={disabled} onChange={event => { add([...(event.target.files ?? [])]); event.target.value = '' }} />
      <p className="module-hint">Auswählen oder hierher ziehen. Höchstens {MAX_ATTACHMENTS} Dateien, zusammen {formatFileSize(MAX_ATTACHMENT_BYTES)}{used > 0 && ` – belegt: ${formatFileSize(used)}`}.</p>
      {error && <p className="form-error" role="alert">{error}</p>}
      {(kept.length > 0 || files.length > 0) && (
        <ul className="mail-files" aria-label="Angehängte Dateien">
          {kept.map(file => <li key={file.id}><span>{file.filename} ({formatFileSize(file.size_bytes)})</span><button type="button" className="btn btn--secondary btn--sm" disabled={disabled} aria-label={`${file.filename} entfernen`} onClick={() => onChange(kept.filter(item => item !== file), files)}>Entfernen</button></li>)}
          {files.map((file, index) => <li key={`${file.name}-${index}`}><span>{file.name} ({formatFileSize(file.size)})</span><button type="button" className="btn btn--secondary btn--sm" disabled={disabled} aria-label={`${file.name} entfernen`} onClick={() => onChange(kept, files.filter(item => item !== file))}>Entfernen</button></li>)}
        </ul>
      )}
    </div>
  )
}
