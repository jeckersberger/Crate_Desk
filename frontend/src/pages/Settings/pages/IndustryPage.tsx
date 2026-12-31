import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { INDUSTRY_GROUPS, INDUSTRY_PROFILES, type FieldKind } from '../../../config/industryProfiles'
import { language, original, rememberTerms, translated } from '../../../i18n/runtime'
import { CREW_TERMS, PROJECT_TERMS, WAREHOUSE_TERMS } from '../../../i18n/terms'
import { configValues } from '../../../services/configValues'
import { FIELD_KINDS, INDUSTRY_KEY, industryDefaults, MAX_FIELDS, MAX_INSPECTIONS, readIndustry, saveIndustry, type IndustrySettings } from '../../../services/industry'
import { SaveFooter, SettingPage } from '../SettingPage'
import '../Settings.scss'

interface Draft extends Omit<IndustrySettings, 'inspections'> { inspections: { name: string; days: string; steps: string }[] }

// Gespeichert wird auf Deutsch, gezeigt in der Sprache des Benutzers.
const toDraft = (settings: IndustrySettings): Draft => ({
  ...settings, fields: settings.fields.map(field => ({ ...field, name: translated(field.name) })),
  inspections: settings.inspections.map(item => ({ name: translated(item.name), days: String(item.days), steps: item.steps.map(translated).join('\n') })),
})
const fromDraft = (draft: Draft): IndustrySettings => ({
  ...draft, fields: draft.fields.map(field => ({ ...field, name: original(field.name.trim()) })),
  inspections: draft.inspections.map(item => ({ name: original(item.name.trim()), days: Number(item.days), steps: item.steps.split('\n').map(step => original(step.trim())).filter(Boolean) })),
})

function problemOf(draft: Draft): string {
  const names = draft.fields.map(field => field.name.trim())
  if (names.some(name => !name)) return 'Bitte jedem eigenen Feld einen Namen geben oder es entfernen.'
  if (new Set(names).size < names.length) return 'Zwei eigene Felder haben denselben Namen.'
  if (draft.inspections.some(item => !item.name.trim())) return 'Bitte jeder Prüfung einen Namen geben oder sie entfernen.'
  if (draft.inspections.some(item => !/^\d{1,4}$/.test(item.days.trim()) || Number(item.days) < 1 || Number(item.days) > 3650)) return 'Der Abstand einer Prüfung muss zwischen 1 und 3650 Tagen liegen.'
  return ''
}

export default function IndustryPage() {
  const client = useQueryClient()
  const stored = useQuery({ queryKey: ['config', INDUSTRY_KEY], queryFn: () => configValues.get(INDUSTRY_KEY) })
  const [draft, setDraft] = useState<Draft | null>(null)
  useEffect(() => { if (stored.data !== undefined) setDraft(toDraft(readIndustry(stored.data))) }, [stored.data])
  const save = useMutation<IndustrySettings, Error, IndustrySettings>({
    mutationFn: saveIndustry,
    onSuccess: saved => {
      client.setQueryData(['config', INDUSTRY_KEY], saved)
      // Viele Texte werden schon beim Laden der Seite gelesen.
      if (rememberTerms(saved.terms)) window.location.reload()
    },
  })
  const change = (part: Partial<Draft>) => { save.reset(); setDraft(current => current && { ...current, ...part }) }
  const field = (index: number, part: Partial<Draft['fields'][number]>) => draft && change({ fields: draft.fields.map((row, at) => at === index ? { ...row, ...part } : row) })
  const inspection = (index: number, part: Partial<Draft['inspections'][number]>) => draft && change({ inspections: draft.inspections.map((row, at) => at === index ? { ...row, ...part } : row) })
  const german = language() === 'de'
  const term = (key: 'project' | 'crew' | 'warehouse', label: string, options: { id: string; name: string }[]) => draft && (
    <div className="sp-field">
      <label className="sp-label" htmlFor={`term-${key}`}>{label}</label>
      <select id={`term-${key}`} className="sp-select" value={draft.terms[key]} onChange={event => change({ terms: { ...draft.terms, [key]: event.target.value } })}>
        {options.map(option => <option key={option.id} value={option.id}>{option.name}</option>)}
      </select>
    </div>
  )

  return (
    <SettingPage title="Branche" intro="Passt Begriffe, Felder und Prüfungen an Ihre Arbeit an." loading={stored.isLoading} loadError={draft ? null : stored.error} reload={() => void stored.refetch()}>
      {draft && <>
        <div className="sp-card"><h3 className="sp-card__title">Ihre Branche</h3>
          <div className="sp-field">
            <label className="sp-label" htmlFor="industry-id">Branche</label>
            <select id="industry-id" className="sp-select" value={draft.id} onChange={event => { save.reset(); setDraft(toDraft(industryDefaults(event.target.value))) }}>
              <option value="">Keine Vorgabe</option>
              {INDUSTRY_GROUPS.map(group => (
                <optgroup key={group.id} label={group.label}>
                  {group.profiles.map(id => INDUSTRY_PROFILES[id] && <option key={id} value={id}>{INDUSTRY_PROFILES[id].label}</option>)}
                </optgroup>
              ))}
            </select>
          </div>
          <p>Beim Wechsel werden Begriffe, Felder und Prüfungen unten durch die Vorschläge der neuen Branche ersetzt. Gespeichert wird erst mit „Speichern“. Passende Kategorien finden Sie danach unter <Link to="/settings/categories">Kategorien</Link>.</p>
        </div>
        <div className="sp-card"><h3 className="sp-card__title">Begriffe</h3>
          <p>So heißen diese Dinge überall in der Oberfläche. Rechnungen und Angebote bleiben unverändert.</p>
          <div className="sp-grid">
            {term('project', 'Wofür Sie Geräte herausgeben', PROJECT_TERMS.map(item => ({ id: item.id, name: german ? item.many : item.en[1] })))}
            {german && term('crew', 'Ihre Leute im Einsatz', CREW_TERMS.map(item => ({ id: item.id, name: item.one })))}
            {german && term('warehouse', 'Wo die Geräte liegen', WAREHOUSE_TERMS.map(item => ({ id: item.id, name: item.one })))}
          </div>
        </div>
        <div className="sp-card"><h3 className="sp-card__title">Eigene Felder für Geräte</h3>
          <p>Diese Felder stehen in jedem Geräteformular. Die Suche findet auch ihre Werte, zum Beispiel ein Kennzeichen. Nach dem Umbenennen eines Felds stehen schon eingetragene Werte weiter unter dem alten Namen.</p>
          {draft.fields.map((row, index) => (
            <div key={index} className="sp-row">
              <div className="sp-field"><label className="sp-label" htmlFor={`field-name-${index}`}>Feld {index + 1}</label><input id={`field-name-${index}`} className="sp-input" maxLength={100} value={row.name} onChange={event => field(index, { name: event.target.value })} /></div>
              <div className="sp-field"><label className="sp-label" htmlFor={`field-kind-${index}`}>Art von Feld {index + 1}</label><select id={`field-kind-${index}`} className="sp-select" value={row.kind} onChange={event => field(index, { kind: event.target.value as FieldKind })}>{Object.entries(FIELD_KINDS).map(([value, label]) => <option key={value} value={value}>{label}</option>)}</select></div>
              <button type="button" className="sp-btn sp-btn--secondary" aria-label={`Feld ${index + 1} entfernen`} onClick={() => change({ fields: draft.fields.filter((_, at) => at !== index) })}>Entfernen</button>
            </div>
          ))}
          <button type="button" className="sp-btn sp-btn--secondary" disabled={draft.fields.length >= MAX_FIELDS} onClick={() => change({ fields: [...draft.fields, { name: '', kind: 'text' }] })}>Feld hinzufügen</button>
        </div>
        <div className="sp-card"><h3 className="sp-card__title">Vorlagen für Prüfungen</h3>
          <p>Stehen beim Anlegen eines Wartungsplans zur Auswahl. Die Abstände sind nur Vorschläge: Maßgeblich sind die Vorschriften, der Hersteller und Ihre Gefährdungsbeurteilung.</p>
          {draft.inspections.map((row, index) => (
            <div key={index} className="sp-row sp-row--ruled">
              <div className="sp-field"><label className="sp-label" htmlFor={`inspection-name-${index}`}>Prüfung {index + 1}</label><input id={`inspection-name-${index}`} className="sp-input" maxLength={120} value={row.name} onChange={event => inspection(index, { name: event.target.value })} /></div>
              <div className="sp-field"><label className="sp-label" htmlFor={`inspection-days-${index}`}>Abstand in Tagen</label><input id={`inspection-days-${index}`} className="sp-input" type="number" min={1} max={3650} value={row.days} onChange={event => inspection(index, { days: event.target.value })} /></div>
              <button type="button" className="sp-btn sp-btn--secondary" aria-label={`Prüfung ${index + 1} entfernen`} onClick={() => change({ inspections: draft.inspections.filter((_, at) => at !== index) })}>Entfernen</button>
              <div className="sp-field sp-row__wide"><label className="sp-label" htmlFor={`inspection-steps-${index}`}>Prüfpunkte (je Zeile einer)</label><textarea id={`inspection-steps-${index}`} className="sp-textarea" value={row.steps} onChange={event => inspection(index, { steps: event.target.value })} /></div>
            </div>
          ))}
          <button type="button" className="sp-btn sp-btn--secondary" disabled={draft.inspections.length >= MAX_INSPECTIONS} onClick={() => change({ inspections: [...draft.inspections, { name: '', days: '365', steps: '' }] })}>Prüfung hinzufügen</button>
        </div>
        <SaveFooter save={save} problem={problemOf(draft)} onSave={() => save.mutate(fromDraft(draft))} />
      </>}
    </SettingPage>
  )
}
