import { asObject, asText } from '../configObject'
import { SaveFooter, SettingPage } from '../SettingPage'
import { useSetting } from '../useSetting'
import '../Settings.scss'

export default function TermsConditionsPage() {
  const { form, change, save, loading, loadError, reload } = useSetting('terms-conditions', raw => asText(asObject(raw).text), text => ({ text: text.trim() }))
  return (
    <SettingPage title="Allgemeine Geschäftsbedingungen" intro="Der Text wird als eigene Seite an Angebots-PDFs angehängt. Ohne Text entfällt die Seite." loading={loading} loadError={loadError} reload={reload}>
      {form !== null && <>
        <div className="sp-card">
          <label className="sp-label" htmlFor="terms-text">AGB-Text</label>
          <textarea id="terms-text" className="sp-textarea" value={form} onChange={event => change(event.target.value)} style={{ minHeight: 300 }} />
        </div>
        <SaveFooter save={save} onSave={() => save.mutate(form)} />
      </>}
    </SettingPage>
  )
}
