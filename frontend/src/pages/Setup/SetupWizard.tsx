import { useState, type ComponentType } from 'react'
import { useMutation } from '@tanstack/react-query'
import axios from 'axios'
import { useNavigate } from 'react-router-dom'
import { Package } from 'lucide-react'
import { apiErrorMessage } from '../../services/apiError'
import { setupApi } from '../../services/setup'
import AdminStep from './steps/AdminStep'
import CompanyStep from './steps/CompanyStep'
import ConfirmStep from './steps/ConfirmStep'
import IndustryStep from './steps/IndustryStep'
import ModulesStep from './steps/ModulesStep'
import TokenStep from './steps/TokenStep'
import { INITIAL_FORM, STEPS, toSetupInput, validateStep, type FormErrors, type SetupForm, type StepProps, type StepType } from './setupForm'
import './SetupWizard.scss'

const STEP_VIEWS: Record<StepType, ComponentType<StepProps>> = {
  token: TokenStep, industry: IndustryStep, company: CompanyStep, admin: AdminStep, modules: ModulesStep, confirm: ConfirmStep,
}

function setupErrorMessage(error: unknown): string {
  return apiErrorMessage(error, axios.isAxiosError(error) && error.response?.status === 409 ? 'Die Einrichtung wurde bereits abgeschlossen.' : 'Die Einrichtung ist fehlgeschlagen.')
}

export default function SetupWizard() {
  const navigate = useNavigate()
  const [stepIndex, setStepIndex] = useState(0)
  const [form, setForm] = useState<SetupForm>(INITIAL_FORM)
  const [errors, setErrors] = useState<FormErrors>({})
  const setup = useMutation({
    mutationFn: (input: SetupForm) => setupApi.complete(toSetupInput(input)),
    onSuccess: ({ unsaved }, input) => {
      // Die Anmeldung füllt die Firmenkennung der gerade angelegten Firma vor.
      try { localStorage.setItem('cd_tenant', input.slug) } catch { /* Ohne Speicher tippt man sie ein. */ }
      if (unsaved.length === 0) navigate('/login')
    },
  })
  const step = STEPS[stepIndex].type
  const StepView = STEP_VIEWS[step]

  const change = (values: Partial<SetupForm>) => {
    setForm(previous => ({ ...previous, ...values }))
    setErrors(previous => ({ ...previous, ...Object.fromEntries(Object.keys(values).map(key => [key, undefined])) }))
  }
  const goTo = (index: number) => { setup.reset(); setErrors({}); setStepIndex(index) }
  const next = () => {
    const problems = validateStep(step, form)
    if (Object.keys(problems).length > 0) setErrors(problems)
    else goTo(stepIndex + 1)
  }

  return (
    <div className="setup-page">
      <div className="setup-card">
        <div className="setup-card__header">
          <div className="setup-card__logo"><Package size={40} strokeWidth={1.5} aria-hidden="true" /></div>
          <h1 className="setup-card__title">CrateDesk</h1>
          <p className="setup-card__subtitle">Ersteinrichtung</p>
        </div>

        <div className="setup-progress">
          <div className="setup-progress__steps">
            {STEPS.map(({ type, label }, index) => (
              <div key={type} title={label} aria-current={index === stepIndex ? 'step' : undefined} className={`setup-progress__step ${index === stepIndex ? 'setup-progress__step--active' : index < stepIndex ? 'setup-progress__step--completed' : ''}`}>
                <div className="setup-progress__dot">{index < stepIndex ? '✓' : index + 1}</div>
                {index < STEPS.length - 1 && <div className="setup-progress__line" />}
              </div>
            ))}
          </div>
        </div>

        <div className="setup-content">
          {setup.isSuccess && setup.data.unsaved.length > 0 ? (
            <div className="setup-step" role="status">
              <h2 className="setup-step__title">Firma und Admin-Konto sind angelegt</h2>
              <p className="setup-step__description">Nicht gespeichert wurden: {setup.data.unsaved.join(', ')}. Bitte tragen Sie diese Angaben nach der Anmeldung in den Einstellungen ein.</p>
              <div className="setup-actions"><button type="button" className="setup-actions__button setup-actions__button--primary" onClick={() => navigate('/login')}>Zur Anmeldung</button></div>
            </div>
          ) : (
            <>
              {setup.isError && <div className="setup-error" role="alert"><strong>Fehler:</strong> {setupErrorMessage(setup.error)}</div>}
              <StepView form={form} errors={errors} change={change} />
              <div className="setup-actions">
                <button type="button" className="setup-actions__button setup-actions__button--secondary" onClick={() => goTo(stepIndex - 1)} disabled={stepIndex === 0 || setup.isPending}>Zurück</button>
                {step !== 'confirm'
                  ? <button type="button" className="setup-actions__button setup-actions__button--primary" onClick={next}>Weiter</button>
                  : <button type="button" className="setup-actions__button setup-actions__button--primary" onClick={() => setup.mutate(form)} disabled={setup.isPending}>{setup.isPending ? 'Wird eingerichtet…' : 'Einrichtung abschließen'}</button>}
              </div>
            </>
          )}
        </div>
      </div>
    </div>
  )
}
