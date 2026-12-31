import { LANGUAGES, language, rememberLanguage } from '../../i18n/runtime'
import './LanguageLinks.scss'

/** Sprachwahl für Seiten ohne Anmeldung; sie gilt für diesen Browser. */
export default function LanguageLinks() {
  return (
    <span className="language-links">
      {LANGUAGES.filter(entry => entry.code !== language()).map(entry => (
        <button key={entry.code} type="button" lang={entry.code} onClick={() => { if (rememberLanguage(entry.code)) window.location.reload() }}>{entry.name}</button>
      ))}
    </span>
  )
}
