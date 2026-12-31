import { COUNTRIES } from '../../../config/countries'
import { INDUSTRY_PROFILES } from '../../../config/industryProfiles'
import { MODULES } from '../../../config/modules'
import type { StepProps } from '../setupForm'

function Section({ title, rows }: { title: string; rows: [label: string, value: string][] }) {
  return (
    <div className="setup-summary__section">
      <h3 className="setup-summary__heading">{title}</h3>
      {rows.filter(([, value]) => value).map(([label, value]) => (
        <div key={label} className="setup-summary__item"><span className="setup-summary__label">{label}:</span><span className="setup-summary__value">{value}</span></div>
      ))}
    </div>
  )
}

export default function ConfirmStep({ form }: StepProps) {
  const country = COUNTRIES.find(([code]) => code === form.country)?.[1] ?? form.country
  const active = MODULES.filter(module => form.modules.includes(module.id))
  const hidden = MODULES.length - active.length
  return (
    <div className="setup-step">
      <h2 className="setup-step__title">Bestätigung</h2>
      <p className="setup-step__description">Überprüfen Sie Ihre Eingaben, bevor Sie die Einrichtung abschließen.</p>
      <div className="setup-summary">
        <Section title="Branche" rows={[['Branchenprofil', INDUSTRY_PROFILES[form.industry]?.label ?? '']]} />
        <Section title="Firmenangaben" rows={[
          ['Firmenname', form.companyName], ['Firmenkürzel', form.slug],
          ['Adresse', [form.street, `${form.zip} ${form.city}`.trim(), country].filter(Boolean).join(', ')],
          ['Geschäftsführung', form.managingDirector], ['USt-IdNr.', form.vatId], ['Handelsregister', form.tradeRegister],
        ]} />
        <Section title="Admin-Konto" rows={[['Name', `${form.firstName} ${form.lastName}`.trim()], ['E-Mail', form.email]]} />
        <div className="setup-summary__section">
          <h3 className="setup-summary__heading">Aktive Module</h3>
          <div className="setup-summary__modules">
            {active.map(({ id, name, icon: Icon }) => <div key={id} className="setup-summary__module-tag"><Icon size={14} /><span>{name}</span></div>)}
          </div>
          {hidden > 0 && <p className="setup-summary__module-note">{hidden === 1 ? 'Ein weiteres Modul kann' : `${hidden} weitere Module können`} später aktiviert werden.</p>}
        </div>
      </div>
    </div>
  )
}
