import { PASSWORD_RULES, type StepProps } from '../setupForm'
import SetupField from './SetupField'

export default function AdminStep({ form, errors, change }: StepProps) {
  return (
    <div className="setup-step">
      <h2 className="setup-step__title">Admin-Konto</h2>
      <p className="setup-step__description">Erstellen Sie das Administratorkonto für die Anmeldung.</p>
      <div className="setup-form__row">
        <SetupField id="first_name" label="Vorname" required value={form.firstName} error={errors.firstName} onValue={firstName => change({ firstName })} autoComplete="given-name" />
        <SetupField id="last_name" label="Nachname" required value={form.lastName} error={errors.lastName} onValue={lastName => change({ lastName })} autoComplete="family-name" />
      </div>
      <SetupField id="admin_email" label="E-Mail-Adresse" required type="email" value={form.email} error={errors.email} onValue={email => change({ email })} autoComplete="email" />
      <SetupField id="admin_password" label="Passwort" required type="password" value={form.password} error={errors.password} onValue={password => change({ password })} autoComplete="new-password">
        <ul style={{ listStyle: 'none', padding: 0, margin: '0.5rem 0 0', fontSize: '0.8rem' }}>
          {PASSWORD_RULES.map(({ label, matches }) => {
            const met = matches(form.password)
            const color = !form.password ? 'var(--color-text-muted)' : met ? '#10b981' : '#ef4444'
            return <li key={label} style={{ marginBottom: '0.15rem', color }}>{!form.password ? '○' : met ? '✓' : '✗'} {label}</li>
          })}
        </ul>
      </SetupField>
      <SetupField id="confirm_password" label="Passwort bestätigen" required type="password" value={form.passwordRepeat} error={errors.passwordRepeat} onValue={passwordRepeat => change({ passwordRepeat })} autoComplete="new-password" />
    </div>
  )
}
