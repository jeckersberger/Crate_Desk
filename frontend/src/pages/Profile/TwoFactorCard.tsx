import { useState, type FormEvent, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ShieldCheck } from 'lucide-react'
import RecoveryCodes from '../../components/TwoFactor/RecoveryCodes'
import TwoFactorKeyView from '../../components/TwoFactor/TwoFactorKeyView'
import { apiErrorMessage } from '../../services/apiError'
import { twoFactorApi, type TwoFactorKey, type TwoFactorState } from '../../services/twoFactor'
import PasswordInput from './PasswordInput'

type View = 'overview' | 'password' | 'scan' | 'codes' | 'renew' | 'disable'

interface ConfirmProps {
  children?: ReactNode
  password?: boolean
  code?: string
  submitLabel: string
  danger?: boolean
  send: (password: string, code: string) => Promise<unknown>
  onCancel: () => void
}

/** Fragt Passwort und/oder Code ab; der Server prüft beides. */
function ConfirmForm({ children, password = false, code: codeLabel, submitLabel, danger, send, onCancel }: ConfirmProps) {
  const [secret, setSecret] = useState('')
  const [code, setCode] = useState('')
  const request = useMutation({ mutationFn: () => send(secret, code.trim()), onError: () => setCode('') })
  const ready = (!password || secret !== '') && (!codeLabel || code.trim() !== '')
  const submit = (event: FormEvent) => { event.preventDefault(); if (ready) request.mutate() }
  return (
    <form className="profile__form" onSubmit={submit}>
      {children}
      {password && <div className="profile__formGroup"><PasswordInput id="two-factor-password" label="Ihr Passwort" value={secret} onChange={setSecret} autoComplete="current-password" /></div>}
      {codeLabel && (
        <div className="profile__formGroup">
          <label className="profile__label" htmlFor="two-factor-code">{codeLabel}</label>
          <input id="two-factor-code" className="profile__input" value={code} maxLength={40} autoComplete="one-time-code" spellCheck={false} placeholder="123 456" onChange={event => setCode(event.target.value)} />
        </div>
      )}
      {request.isError && <span className="profile__error" role="alert">{apiErrorMessage(request.error, 'Die Änderung wurde nicht gespeichert.')}</span>}
      <div className="profile__actions">
        <button type="submit" className={`profile__btn ${danger ? 'profile__btn--danger' : ''}`} disabled={!ready || request.isPending}>{request.isPending ? 'Einen Moment…' : submitLabel}</button>
        <button type="button" className="profile__link" onClick={onCancel}>Abbrechen</button>
      </div>
    </form>
  )
}

function Overview({ state, notice, onChoose }: { state: TwoFactorState; notice: string; onChoose: (view: View) => void }) {
  if (!state.enabled) {
    return (
      <div className="profile__form">
        <p className="profile__text">Schützt Ihr Konto, auch wenn jemand Ihr Passwort kennt: Bei jeder Anmeldung geben Sie zusätzlich einen Code von Ihrem Handy ein.</p>
        {state.mandatory && <p className="profile__text" role="status"><strong>Ihre Firma schreibt das für Ihr Konto vor.</strong> Spätestens bei der nächsten Anmeldung müssen Sie es einrichten.</p>}
        {notice && <span className="profile__hint" role="status">{notice}</span>}
        <button type="button" className="profile__btn" onClick={() => onChoose('password')}><ShieldCheck size={16} />Einrichten</button>
      </div>
    )
  }
  const left = state.recoveryCodesLeft
  return (
    <div className="profile__form">
      <p className="profile__text"><strong>Eingeschaltet{state.enabledAt ? ` seit ${new Date(state.enabledAt).toLocaleDateString('de-DE')}` : ''}.</strong> {left === 0 ? 'Es ist kein Wiederherstellungscode mehr übrig. Bitte jetzt neue erzeugen.' : `Noch ${left} von 10 Wiederherstellungscodes übrig.`}{left > 0 && left <= 3 ? ' Bitte bald neue erzeugen.' : ''}</p>
      {notice && <span className="profile__hint" role="status">{notice}</span>}
      <div className="profile__actions">
        <button type="button" className="profile__btn" onClick={() => onChoose('renew')}>Neue Wiederherstellungscodes</button>
        {!state.mandatory && <button type="button" className="profile__btn profile__btn--danger" onClick={() => onChoose('disable')}>Ausschalten</button>}
      </div>
      {state.mandatory && <span className="profile__hint">Ihre Firma schreibt die Anmeldung in zwei Schritten vor. Sie lässt sich deshalb nicht ausschalten.</span>}
    </div>
  )
}

export default function TwoFactorCard() {
  const queryClient = useQueryClient()
  const state = useQuery({ queryKey: ['two-factor'], queryFn: twoFactorApi.state })
  const [view, setView] = useState<View>('overview')
  const [key, setKey] = useState<TwoFactorKey | null>(null)
  const [codes, setCodes] = useState<string[]>([])
  const [notice, setNotice] = useState('')

  const show = (next: View) => { setNotice(''); setKey(null); setView(next) }
  const changed = () => {
    void queryClient.invalidateQueries({ queryKey: ['two-factor'] })
    void queryClient.invalidateQueries({ queryKey: ['sessions'] })
  }
  const showCodes = (next: string[]) => { setKey(null); setCodes(next); setView('codes'); changed() }
  const cancel = () => show('overview')

  const content = () => {
    if (state.isLoading) return <p className="profile__text">Wird geladen…</p>
    if (!state.data) {
      return (
        <div className="profile__form">
          <span className="profile__error" role="alert">{apiErrorMessage(state.error, 'Der Stand konnte nicht geladen werden.')}</span>
          <button type="button" className="profile__btn" onClick={() => void state.refetch()}>Erneut laden</button>
        </div>
      )
    }
    if (view === 'codes') {
      return <RecoveryCodes codes={codes} doneLabel="Fertig" doneClass="profile__btn" onDone={() => { show('overview'); setCodes([]); setNotice('Gespeichert. Alle anderen Sitzungen wurden beendet.') }} />
    }
    if (view === 'password') {
      return (
        <ConfirmForm key="password" password submitLabel="Weiter" onCancel={cancel} send={async password => { setKey(await twoFactorApi.setup(password)); setView('scan') }}>
          <p className="profile__text">Sie brauchen Ihr Handy mit einer Authenticator-App. Bitte bestätigen Sie zuerst Ihr Passwort.</p>
        </ConfirmForm>
      )
    }
    if (view === 'scan' && key) {
      return (
        <ConfirmForm key="scan" code="Code aus der App" submitLabel="Einschalten" onCancel={cancel} send={async (_, code) => showCodes(await twoFactorApi.enable(code))}>
          <TwoFactorKeyView value={key} />
          <p className="profile__text">Geben Sie danach den sechsstelligen Code ein, den die App anzeigt. Erst dann ist der zweite Schritt eingeschaltet.</p>
        </ConfirmForm>
      )
    }
    if (view === 'renew') {
      return (
        <ConfirmForm key="renew" password code="Code aus der App oder Wiederherstellungscode" submitLabel="Neue Codes erzeugen" onCancel={cancel} send={async (password, code) => showCodes(await twoFactorApi.renewCodes(password, code))}>
          <p className="profile__text">Die bisherigen Wiederherstellungscodes gelten danach nicht mehr.</p>
        </ConfirmForm>
      )
    }
    if (view === 'disable') {
      return (
        <ConfirmForm key="disable" password code="Code aus der App oder Wiederherstellungscode" submitLabel="Ausschalten" danger onCancel={cancel}
          send={async (password, code) => { await twoFactorApi.disable(password, code); changed(); show('overview'); setNotice('Ausgeschaltet. Alle anderen Sitzungen wurden beendet.') }}>
          <p className="profile__text">Danach reicht für die Anmeldung wieder das Passwort allein.</p>
        </ConfirmForm>
      )
    }
    return <Overview state={state.data} notice={notice} onChoose={show} />
  }

  return (
    <div className="profile__card">
      <div className="profile__cardHeader"><ShieldCheck size={20} /><h2>Anmeldung in zwei Schritten</h2></div>
      {content()}
    </div>
  )
}
