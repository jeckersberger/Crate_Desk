import { useState, type FormEvent } from 'react'
import { useMutation } from '@tanstack/react-query'
import RecoveryCodes from '../components/TwoFactor/RecoveryCodes'
import TwoFactorKeyView from '../components/TwoFactor/TwoFactorKeyView'
import { Input } from '../components/Form/Input'
import { apiErrorMessage } from '../services/apiError'
import type { SecondStep, SignIn } from '../services/auth'
import { secondStepApi, signInExpired } from '../services/twoFactor'

interface Props {
  step: SecondStep
  onSignIn: (result: SignIn) => void
  /** Zurück zum Passwort, mit einer Erklärung, wenn die Anmeldung abgelaufen ist. */
  onRestart: (message: string) => void
}

const wrongCode = 'Der Code konnte nicht geprüft werden.'

function Header({ title, children }: { title: string; children: string }) {
  return (
    <div className="login-card__header">
      <p className="login-card__eyebrow">Zweiter Schritt</p>
      <h2 className="login-card__title">{title}</h2>
      <p className="login-card__subtitle">{children}</p>
    </div>
  )
}

function useCodeForm<T>(send: (code: string) => Promise<T>, onSuccess: (result: T) => void, onRestart: Props['onRestart']) {
  const [code, setCode] = useState('')
  const [missing, setMissing] = useState(false)
  const request = useMutation({
    mutationFn: send,
    onSuccess,
    onError: error => {
      setCode('')
      if (signInExpired(error)) onRestart(apiErrorMessage(error, 'Die Anmeldung ist abgelaufen. Bitte noch einmal beginnen.'))
    },
  })
  return {
    code, missing, busy: request.isPending,
    error: request.isError ? apiErrorMessage(request.error, wrongCode) : '',
    edit: (value: string) => { setMissing(false); setCode(value) },
    clear: () => { setMissing(false); setCode(''); request.reset() },
    submit: (event: FormEvent) => {
      event.preventDefault()
      if (code.trim()) request.mutate(code.trim())
      else setMissing(true)
    },
  }
}

function CodeInput({ form, recovery = false }: { form: { code: string; missing: boolean; busy: boolean; edit: (value: string) => void }; recovery?: boolean }) {
  return (
    <Input
      key={recovery ? 'recovery' : 'app'}
      id="two-factor-code"
      label={recovery ? 'Wiederherstellungscode' : 'Code aus der App'}
      type="text"
      inputMode={recovery ? 'text' : 'numeric'}
      autoComplete={recovery ? 'off' : 'one-time-code'}
      autoCapitalize="characters"
      spellCheck={false}
      maxLength={40}
      placeholder={recovery ? 'XXXX-XXXX-XXXX-XXXX' : '123 456'}
      value={form.code}
      disabled={form.busy}
      error={form.missing ? 'Bitte den Code eingeben.' : undefined}
      onChange={event => form.edit(event.target.value)}
      autoFocus
    />
  )
}

function Verify({ step, onSignIn, onRestart }: Props) {
  const [recovery, setRecovery] = useState(false)
  const form = useCodeForm(code => secondStepApi.verify(step.challenge, code), onSignIn, onRestart)
  return (
    <>
      <Header title="Code eingeben">
        {recovery ? 'Geben Sie einen der Codes ein, die Sie beim Einrichten aufbewahrt haben. Er gilt danach nicht mehr.' : 'Öffnen Sie die Authenticator-App auf Ihrem Handy und geben Sie den sechsstelligen Code für CrateDesk ein.'}
      </Header>
      <form className="login-form" onSubmit={form.submit} noValidate>
        {form.error && <div className="login-form__error" role="alert">{form.error}</div>}
        <CodeInput form={form} recovery={recovery} />
        <button type="submit" className="login-form__submit" disabled={form.busy}>{form.busy ? 'Wird geprüft…' : 'Anmelden'}</button>
        <div className="login-form__alternatives">
          <button type="button" className="login-form__forgot" disabled={form.busy} onClick={() => { form.clear(); setRecovery(!recovery) }}>
            {recovery ? 'Code aus der App verwenden' : 'Handy nicht zur Hand?'}
          </button>
          <button type="button" className="login-form__cancel" onClick={() => onRestart('')}>Zurück</button>
        </div>
      </form>
      {recovery && <p className="login-form__note">Keine Codes mehr? Ein Administrator Ihrer Firma kann den zweiten Schritt für Sie zurücksetzen.</p>}
    </>
  )
}

function Setup({ step, onSignIn, onRestart }: Props) {
  const [result, setResult] = useState<{ signIn: SignIn; codes: string[] } | null>(null)
  const start = useMutation({
    mutationFn: () => secondStepApi.setup(step.challenge),
    onError: error => { if (signInExpired(error)) onRestart(apiErrorMessage(error, 'Die Anmeldung ist abgelaufen. Bitte noch einmal beginnen.')) },
  })
  const form = useCodeForm(code => secondStepApi.enable(step.challenge, code), setResult, onRestart)
  if (result) {
    return (
      <>
        <Header title="Codes aufbewahren">Der zweite Schritt ist eingeschaltet.</Header>
        <div className="login-form"><RecoveryCodes codes={result.codes} doneLabel="Weiter zu CrateDesk" doneClass="login-form__submit" onDone={() => onSignIn(result.signIn)} /></div>
      </>
    )
  }
  return (
    <>
      <Header title="Zweiten Schritt einrichten">Ihre Firma schreibt für Ihr Konto die Anmeldung in zwei Schritten vor: Neben dem Passwort brauchen Sie künftig einen Code von Ihrem Handy.</Header>
      {start.data ? (
        <form className="login-form" onSubmit={form.submit} noValidate>
          <TwoFactorKeyView value={start.data} />
          <p className="login-form__note login-form__note--inside">Geben Sie danach den sechsstelligen Code ein, den die App anzeigt.</p>
          {form.error && <div className="login-form__error" role="alert">{form.error}</div>}
          <CodeInput form={form} />
          <button type="submit" className="login-form__submit" disabled={form.busy}>{form.busy ? 'Wird geprüft…' : 'Einschalten und anmelden'}</button>
          <div className="login-form__alternatives"><button type="button" className="login-form__cancel" onClick={() => onRestart('')}>Abbrechen</button></div>
        </form>
      ) : (
        <div className="login-form">
          {start.isError && <div className="login-form__error" role="alert">{apiErrorMessage(start.error, 'Die Einrichtung konnte nicht beginnen.')}</div>}
          <p className="login-form__note login-form__note--inside">Sie brauchen Ihr Handy und eine Authenticator-App. Das Einrichten dauert etwa zwei Minuten.</p>
          <button type="button" className="login-form__submit" disabled={start.isPending} onClick={() => start.mutate()}>{start.isPending ? 'Einen Moment…' : 'Jetzt einrichten'}</button>
          <div className="login-form__alternatives"><button type="button" className="login-form__cancel" onClick={() => onRestart('')}>Abbrechen</button></div>
        </div>
      )}
    </>
  )
}

/** Zweiter Schritt der Anmeldung: Code eingeben oder, wenn die Firma es vorschreibt, erst einrichten. */
export default function LoginSecondStep(props: Props) {
  return props.step.setupRequired ? <Setup {...props} /> : <Verify {...props} />
}
