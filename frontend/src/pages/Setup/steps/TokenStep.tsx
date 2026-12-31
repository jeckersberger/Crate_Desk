import type { StepProps } from '../setupForm'
import SetupField from './SetupField'

export default function TokenStep({ form, errors, change }: StepProps) {
  return (
    <div className="setup-step">
      <h2 className="setup-step__title">Setup-Token</h2>
      <p className="setup-step__description">Den Setup-Token zeigt der Server beim Start an: <code>docker compose logs auth | grep setup_token</code>. Jeder Neustart erzeugt einen neuen, bis die Einrichtung abgeschlossen ist.</p>
      <SetupField id="setup_token" label="Setup-Token" type="password" autoComplete="off" value={form.token} error={errors.token} onValue={token => change({ token })} />
    </div>
  )
}
