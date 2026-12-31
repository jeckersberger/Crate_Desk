import { asObject } from '../configObject'
import { SaveFooter, SettingPage } from '../SettingPage'
import { useSetting } from '../useSetting'
import '../Settings.scss'

export default function TaxExemptionPage() {
  const { form, change, save, loading, loadError, reload } = useSetting('finance.kleinunternehmer', raw => asObject(raw).enabled === true, enabled => ({ enabled }))
  return (
    <SettingPage title="Kleinunternehmerregelung" intro="Umsatzsteuerbefreiung nach § 19 UStG." loading={loading} loadError={loadError} reload={reload}>
      {form !== null && <>
        <div className="sp-card">
          <label className="sp-toggle">
            <div className="sp-toggle__label"><strong>Kleinunternehmerregelung anwenden</strong><span>Neue Belege werden ohne Umsatzsteuer erstellt.</span></div>
            <input type="checkbox" checked={form} onChange={event => change(event.target.checked)} />
          </label>
          <p>Bestehende Belege ändern sich nicht. Ob Sie die Umsatzgrenzen einhalten, prüft CrateDesk nicht.</p>
        </div>
        <SaveFooter save={save} onSave={() => save.mutate(form)} />
      </>}
    </SettingPage>
  )
}
