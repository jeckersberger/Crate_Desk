import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { LANGUAGES, language, rememberLanguage } from '../../../i18n/runtime'
import { apiErrorMessage } from '../../../services/apiError'
import { authApi } from '../../../services/auth'
import '../Settings.scss'

export default function LocalePage() {
  const [chosen, setChosen] = useState(language())
  const save = useMutation({
    mutationFn: () => authApi.setLanguage(chosen),
    onSuccess: () => { if (rememberLanguage(chosen)) window.location.reload() },
  })
  return (
    <div className="sp-page">
      <div className="sp-header"><h1>Sprache</h1><p>Die Auswahl gilt nur für Ihr Konto, auf jedem Gerät nach der nächsten Anmeldung.</p></div>
      <div className="sp-card">
        <div className="sp-field">
          <label className="sp-label" htmlFor="locale-language">Sprache der Oberfläche</label>
          <select id="locale-language" className="sp-select" value={chosen} onChange={event => { save.reset(); setChosen(event.target.value) }}>
            {LANGUAGES.map(entry => <option key={entry.code} value={entry.code} lang={entry.code}>{entry.name}</option>)}
          </select>
        </div>
        <p>Angebote und Rechnungen richten sich nicht danach.</p>
        {save.isError && <p className="sp-error" role="alert">{apiErrorMessage(save.error, 'Die Sprache konnte nicht gespeichert werden.')}</p>}
        {save.isSuccess && <p role="status">Sprache gespeichert.</p>}
        <button type="button" className="sp-btn sp-btn--primary" disabled={save.isPending} onClick={() => save.mutate()}>{save.isPending ? 'Wird gespeichert…' : 'Speichern'}</button>
      </div>
    </div>
  )
}
