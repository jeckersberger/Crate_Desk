import { MODULES } from '../../../config/modules'
import { modulesFor, type StepProps } from '../setupForm'
import ChoiceCard from './ChoiceCard'

export default function ModulesStep({ form, change }: StepProps) {
  const toggle = (id: string) => change({ modules: form.modules.includes(id) ? form.modules.filter(module => module !== id) : [...form.modules, id] })
  const recommended = modulesFor(form.industry)
  return (
    <div className="setup-step">
      <h2 className="setup-step__title">Module</h2>
      <p className="setup-step__description">Welche Bereiche sollen in der Navigation erscheinen?</p>
      <div className="setup-choices">
        {MODULES.map(({ id, name, description, icon }) => (
          <ChoiceCard key={id} icon={icon} name={name} description={description} selected={form.modules.includes(id)} badge={recommended.includes(id) ? 'Empfohlen' : undefined} onChoose={() => toggle(id)} />
        ))}
      </div>
      <p className="setup-step__hint">Sie können die Auswahl jederzeit in den Einstellungen ändern.</p>
    </div>
  )
}
