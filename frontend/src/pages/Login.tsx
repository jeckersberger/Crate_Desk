import { useState, useEffect, useRef } from 'react'
import { useNavigate, Link, Navigate } from 'react-router-dom'
import { useAuthStore } from '../stores/authStore'
import { authApi, type SecondStep, type SignIn } from '../services/auth'
import { usePublicCompany } from '../services/publicCompany'
import { browserStorage } from '../services/localBrowserStorage'
import { Input } from '../components/Form/Input'
import { LoginLogo } from '../components/CompanyLogo/CompanyLogo'
import LanguageLinks from '../components/LanguageLinks/LanguageLinks'
import { rememberLanguage } from '../i18n/runtime'
import { CalendarDays, FileText, Warehouse } from 'lucide-react'
import LoginSecondStep from './LoginSecondStep'
import './Login.scss'

function getLocalValue(key: string): string | null {
  return browserStorage().getItem(key)
}

function setLocalValue(key: string, value: string) {
  browserStorage().setItem(key, value)
}

function removeLocalValue(key: string) {
  browserStorage().removeItem(key)
}

function LoginPage() {
  const navigate = useNavigate()
  const login = useAuthStore((state) => state.login)
  const isAuthenticated = useAuthStore((state) => state.isAuthenticated)
  const loginInputRef = useRef<HTMLInputElement>(null)

  const [loginId, setLoginId] = useState('')
  const [typedSlug, setTenantSlug] = useState(() => getLocalValue('cd_tenant'))
  const knownSlug = usePublicCompany().data?.slug ?? ''
  const tenantSlug = typedSlug ?? knownSlug
  const [password, setPassword] = useState('')
  const [rememberMe, setRememberMe] = useState(false)
  const [error, setError] = useState('')
  const [fieldErrors, setFieldErrors] = useState<{ login?: string; password?: string; tenant?: string }>({})
  const [isLoading, setIsLoading] = useState(false)
  const [secondStep, setSecondStep] = useState<SecondStep | null>(null)

  useEffect(() => {
    const remembered = getLocalValue('rememberedLogin')
    if (remembered) {
      setLoginId(remembered)
      setRememberMe(true)
    }
    loginInputRef.current?.focus()
  }, [])

  const validateForm = () => {
    const errors: typeof fieldErrors = {}
    if (!tenantSlug.trim()) errors.tenant = 'Firmenkennung ist erforderlich'

    if (!loginId) {
      errors.login = 'Benutzername oder E-Mail ist erforderlich'
    }

    if (!password) {
      errors.password = 'Passwort ist erforderlich'
    } else if (password.length < 6) {
      errors.password = 'Passwort muss mindestens 6 Zeichen haben'
    }

    setFieldErrors(errors)
    return Object.keys(errors).length === 0
  }

  const finish = (result: SignIn) => {
    login(result.token, result.refreshToken, result.user)
    setLocalValue('cd_tenant', tenantSlug.trim())
    if (rememberMe) {
      setLocalValue('rememberedLogin', loginId)
    } else {
      removeLocalValue('rememberedLogin')
    }
    // Die eigene Sprache gilt auf jedem Gerät; dafür startet die Seite einmal neu.
    if (rememberLanguage(result.language)) window.location.replace('/')
    else navigate('/')
  }

  const restart = (message: string) => {
    setSecondStep(null)
    setPassword('')
    setError(message)
  }

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')

    if (!validateForm()) {
      return
    }

    setIsLoading(true)

    try {
      // Backend accepts username or email in the "email" field
      const response = await authApi.login(loginId, password, tenantSlug)
      if ('secondStep' in response) {
        setPassword('')
        setSecondStep(response.secondStep)
      } else {
        finish(response.signIn)
      }
    } catch (err: unknown) {
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
      const errorResponse = (err as any)?.response
      let errorMessage = 'Anmeldung fehlgeschlagen. Bitte überprüfen Sie Ihre Anmeldedaten.'

      if (errorResponse?.status === 401) {
        errorMessage = 'Ungültiger Benutzername/E-Mail oder Passwort.'
      } else if (errorResponse?.status === 429) {
        errorMessage = 'Zu viele Anmeldeversuche. Bitte warten Sie ein paar Minuten.'
      } else if (typeof errorResponse?.data?.error?.message === 'string') {
        errorMessage = errorResponse.data.error.message
      } else if ((err as Error)?.message) {
        errorMessage = (err as Error).message
      }

      setError(errorMessage)
    } finally {
      setIsLoading(false)
    }
  }

  if (isAuthenticated) {
    return <Navigate to="/" replace />
  }

  return (
    <div className="login-page">
      <main className="login-shell" aria-label="CrateDesk Anmeldung">
        <section className="login-workbench" aria-label="Über CrateDesk">
          <div className="login-workbench__brand">
            <LoginLogo><span className="login-workbench__mark" aria-hidden="true">CD</span></LoginLogo>
            <div>
              <h1>CrateDesk</h1>
              <p>Lager, Vermietung und Scannerbetrieb</p>
            </div>
          </div>

          <ul className="login-workbench__points">
            <li><Warehouse size={18} aria-hidden="true" />Bestand, Ausgabe und Rücknahme</li>
            <li><CalendarDays size={18} aria-hidden="true" />Projekte, Personal und Fahrten</li>
            <li><FileText size={18} aria-hidden="true" />Angebote und Rechnungen</li>
          </ul>
        </section>

        <section className="login-card" aria-label="Anmelden">
          {secondStep ? <LoginSecondStep step={secondStep} onSignIn={finish} onRestart={restart} /> : <>
          <div className="login-card__header">
            <p className="login-card__eyebrow">Anmeldung</p>
            <h2 className="login-card__title">Arbeitsbereich öffnen</h2>
            <p className="login-card__subtitle">
              Melden Sie sich mit Ihrem Firmenkonto an.
            </p>
          </div>

          <form className="login-form" onSubmit={handleSubmit}>
            {error && (
              <div className="login-form__error" role="alert">
                <strong>Fehler:</strong> {error}
              </div>
            )}

            <Input
              id="tenant-slug"
              label="Firmenkennung"
              type="text"
              value={tenantSlug}
              data-prefilled={knownSlug}
              onChange={(e) => {
                setTenantSlug(e.target.value)
                if (fieldErrors.tenant) setFieldErrors({ ...fieldErrors, tenant: undefined })
              }}
              disabled={isLoading}
              error={fieldErrors.tenant}
              autoComplete="organization"
              autoCapitalize="none"
              spellCheck={false}
            />

            <Input
              id="login"
              ref={loginInputRef}
              label="Benutzername oder E-Mail"
              type="text"
              value={loginId}
              onChange={(e) => {
                setLoginId(e.target.value)
                if (fieldErrors.login) setFieldErrors({ ...fieldErrors, login: undefined })
              }}
              placeholder="name@firma.de"
              disabled={isLoading}
              error={fieldErrors.login}
              autoComplete="username"
            />

            <Input
              id="password"
              label="Passwort"
              type="password"
              value={password}
              onChange={(e) => {
                setPassword(e.target.value)
                if (fieldErrors.password) setFieldErrors({ ...fieldErrors, password: undefined })
              }}
              placeholder="Passwort eingeben"
              disabled={isLoading}
              error={fieldErrors.password}
              autoComplete="current-password"
            />

            <div className="login-form__options">
              <div className="login-form__remember">
                <input
                  id="remember-me"
                  type="checkbox"
                  checked={rememberMe}
                  onChange={(e) => setRememberMe(e.target.checked)}
                  disabled={isLoading}
                />
                <label htmlFor="remember-me">Anmeldedaten merken</label>
              </div>
              <button
                type="button"
                className="login-form__forgot"
                onClick={() => navigate('/forgot-password')}
                disabled={isLoading}
              >
                Passwort vergessen?
              </button>
            </div>

            <button
              type="submit"
              className="login-form__submit"
              disabled={isLoading}
            >
              {isLoading ? 'Anmeldung läuft...' : 'Anmelden'}
            </button>
          </form>
          </>}

          <div className="login-card__footer">
            <Link to="/impressum">Impressum</Link>
            <span aria-hidden="true">/</span>
            <Link to="/datenschutz">Datenschutz</Link>
            <LanguageLinks />
          </div>
        </section>
      </main>
    </div>
  )
}

export default LoginPage
