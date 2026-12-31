import { useEffect, useMemo, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useCompanyLogo } from '../../../components/CompanyLogo/CompanyLogo'
import { ConfirmationDialog } from '../../../components/Modal/Modal'
import { useLeaveGuard } from '../../../hooks/useLeaveGuard'
import { documentLayouts } from '../../../services/documentLayout'
import { isConflict, wireError } from '../../../services/moduleWire'
import { useAuthStore } from '../../../stores/authStore'
import type { LayoutContent, LayoutSettings, LayoutStyle, LayoutView } from '../../../types/documentLayout'
import { SettingPage } from '../SettingPage'
import { ColumnsSection, DetailsSection, TextsSection } from './ContentSections'
import { LogoCard } from './LogoCard'
import { PreviewPane } from './PreviewPane'
import { FooterSection, LookSection, PlacementSection } from './StyleSections'
import { TranslationSection } from './TranslationSection'
import { SelectField } from './fields'
import '../Settings.scss'
import './LayoutEditor.scss'

interface Draft { revision: number; settings: LayoutSettings; kind: string }
/** Über „Zurück“ im Browser verlassen: Der Entwurf bleibt in dieser Sitzung erhalten. */
let kept: { session: string; draft: Draft } | null = null

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)
/** Ein gerade angelegter, noch leerer Textblock soll die Vorschau nicht aufhalten. */
const forPreview = (settings: LayoutSettings, kind: string): LayoutSettings => {
  const document = settings.documents[kind]
  return { ...settings, documents: { ...settings.documents, [kind]: { ...document, content: { ...document.content, texts: document.content.texts.filter(text => text.title.trim() || text.text.trim()) } } } }
}

function LayoutEditor({ view, onReload }: { view: LayoutView; onReload: () => void }) {
  const client = useQueryClient()
  const session = useAuthStore(state => state.sessionId)
  const [restored] = useState(() => kept?.session === session ? kept.draft : null)
  const [saved, setSaved] = useState(view)
  const [draft, setDraft] = useState<Draft>(restored ?? { revision: view.revision, settings: view.settings, kind: 'invoice' })
  const [resetting, setResetting] = useState<'one' | 'all' | null>(null)
  const [language, setLanguage] = useState('de')
  const { settings, kind } = draft
  const dirty = useMemo(() => !same(settings, saved.settings), [settings, saved.settings])
  const guard = useLeaveGuard(dirty)
  const logo = useCompanyLogo()
  const preview = useMemo(() => forPreview(settings, kind), [settings, kind])

  const latest = useRef<Draft | null>(null)
  const abandoned = useRef(false)
  latest.current = dirty && !abandoned.current ? draft : null
  useEffect(() => {
    kept = null
    return () => { kept = latest.current ? { session, draft: latest.current } : null }
  }, [session])

  const save = useMutation({
    mutationFn: () => documentLayouts.save(draft.revision, settings),
    onSuccess: next => {
      client.setQueryData(['document-layouts'], next)
      setSaved(next)
      setDraft(current => ({ ...current, revision: next.revision, settings: next.settings }))
    },
  })
  const { rules, defaults } = view
  const rule = rules.documents.find(entry => entry.key === kind) ?? rules.documents[0]
  const document = settings.documents[rule.key], style = document.style ?? settings.style
  const change = (next: LayoutSettings) => { if (!save.isIdle) save.reset(); setDraft(current => ({ ...current, settings: next })) }
  const changeDocument = (value: Partial<typeof document>) => change({ ...settings, documents: { ...settings.documents, [rule.key]: { ...document, ...value } } })
  const changeStyle = (value: Partial<LayoutStyle>) => document.style ? changeDocument({ style: { ...document.style, ...value } }) : change({ ...settings, style: { ...settings.style, ...value } })
  const changeContent = (value: Partial<LayoutContent>) => changeDocument({ content: { ...document.content, ...value } })
  const reset = () => {
    if (resetting === 'all') change(defaults)
    else changeDocument(defaults.documents[rule.key])
    setResetting(null)
  }
  const conflict = save.isError && isConflict(save.error)

  return (
    <div className="layout-editor">
      <div className="layout-editor__settings">
        {restored && <p className="layout-note" role="status">Ihre ungespeicherten Änderungen von vorhin sind noch da.</p>}
        <LogoCard />
        <div className="sp-card">
          <div className="sp-field">
            <label className="sp-label" htmlFor="layout-kind">Welchen Beleg möchten Sie gestalten?</label>
            <select id="layout-kind" className="sp-select" value={rule.key} onChange={event => setDraft(current => ({ ...current, kind: event.target.value }))}>
              {rules.documents.map(entry => <option key={entry.key} value={entry.key}>{entry.label}</option>)}
            </select>
          </div>
          <SelectField label="Sprache der Vorschau" value={language} choices={rules.languages} hint="In welcher Sprache ein Beleg gedruckt wird, wählen Sie beim Kunden oder im Beleg selbst." onChange={setLanguage} />
          <fieldset className="layout-scope">
            <legend>Aussehen, Pflichtangaben und Fußzeile gelten</legend>
            <label><input type="radio" name="layout-scope" checked={!document.style} onChange={() => changeDocument({ style: null })} /> für alle Belege gemeinsam</label>
            <label><input type="radio" name="layout-scope" checked={!!document.style} onChange={() => changeDocument({ style: settings.style })} /> nur für „{rule.label}“</label>
          </fieldset>
        </div>
        {language !== 'de' && <TranslationSection rules={rules} language={language} settings={settings} style={style} content={document.content} onChange={translations => change({ ...settings, translations })} />}
        <LookSection style={style} rules={rules} onChange={changeStyle} />
        <PlacementSection style={style} rules={rules} onChange={changeStyle} />
        <FooterSection style={style} rules={rules} onChange={changeStyle} />
        <p className="layout-hint">Die folgenden Einstellungen gelten nur für „{rule.label}“.</p>
        <DetailsSection rule={rule} content={document.content} onChange={changeContent} />
        <ColumnsSection key={rule.key} rule={rule} content={document.content} onChange={changeContent} />
        <TextsSection rule={rule} rules={rules} content={document.content} onChange={changeContent} />
        <div className="layout-actions">
          <button type="button" className="sp-btn sp-btn--secondary" onClick={() => setResetting('one')}>{`„${rule.label}“ zurücksetzen`}</button>
          <button type="button" className="sp-btn sp-btn--secondary" onClick={() => setResetting('all')}>Alle Belege zurücksetzen</button>
        </div>
      </div>
      <div className="layout-editor__side">
        <div className="sp-card layout-save">
          {conflict ? <div role="alert"><p>Jemand anderes hat die Vorlagen inzwischen geändert. Ihre Änderungen wurden nicht gespeichert.</p><button type="button" className="sp-btn sp-btn--secondary" onClick={() => { abandoned.current = true; onReload() }}>Neuen Stand laden und meine Änderungen verwerfen</button></div>
            : save.isError ? <p className="sp-msg--error" role="alert">{wireError(save.error)}</p>
            : <p role="status">{dirty ? 'Es gibt ungespeicherte Änderungen.' : save.isSuccess ? 'Gespeichert' : 'Alles gespeichert.'}</p>}
          <div className="layout-actions">
            <button type="button" className="sp-btn sp-btn--secondary" disabled={!dirty || save.isPending} onClick={() => { save.reset(); setDraft(current => ({ ...current, revision: saved.revision, settings: saved.settings })) }}>Verwerfen</button>
            <button type="button" className="sp-btn sp-btn--primary" disabled={!dirty || save.isPending || conflict} onClick={() => save.mutate()}>{save.isPending ? 'Wird gespeichert …' : 'Speichern'}</button>
          </div>
        </div>
        <PreviewPane document={rule.key} language={language} label={rule.label} settings={preview} logoVersion={logo.dataUpdatedAt} />
      </div>
      <ConfirmationDialog isOpen={guard.asking} title="Ungespeicherte Änderungen" confirmLabel="Ohne Speichern verlassen" danger onClose={guard.stay} onConfirm={() => { abandoned.current = true; setDraft(current => ({ ...current, settings: saved.settings })); guard.leave() }}>
        Ihre Änderungen an den Belegen sind noch nicht gespeichert und gehen verloren.
      </ConfirmationDialog>
      <ConfirmationDialog isOpen={resetting !== null} title="Auf Standard zurücksetzen" confirmLabel="Zurücksetzen" danger onClose={() => setResetting(null)} onConfirm={reset}>
        {resetting === 'all' ? 'Alle Belege erhalten wieder das Aussehen und die Texte von CrateDesk.' : `„${rule.label}“ erhält wieder die Texte und Angaben von CrateDesk und das gemeinsame Aussehen aller Belege.`} Wirksam wird das erst mit „Speichern“.
      </ConfirmationDialog>
    </div>
  )
}

export default function LayoutEditorPage() {
  const [round, setRound] = useState(0)
  const layouts = useQuery({ queryKey: ['document-layouts'], queryFn: documentLayouts.load, gcTime: 0, refetchOnWindowFocus: false, refetchOnReconnect: false })
  const reload = async () => { const next = await layouts.refetch(); if (next.isSuccess) { setRound(round + 1) } }
  return (
    <div className="layout-page">
      <SettingPage title="Belege gestalten" intro="So sehen Ihre Angebote, Rechnungen und Lieferscheine aus. Änderungen gelten für neue Belege; abgeschlossene Rechnungen behalten ihr Aussehen." loading={layouts.isPending} loadError={layouts.data ? null : layouts.error} reload={() => void layouts.refetch()}>
        {layouts.data && <LayoutEditor key={round} view={layouts.data} onReload={() => void reload()} />}
      </SettingPage>
    </div>
  )
}
