import { COUNTRIES } from '../../../config/countries'
import { slugFor, type StepProps } from '../setupForm'
import SetupField from './SetupField'

export default function CompanyStep({ form, errors, change }: StepProps) {
  // The short name follows the company name until somebody edits it.
  const renameCompany = (companyName: string) => change(form.slug === slugFor(form.companyName) ? { companyName, slug: slugFor(companyName) } : { companyName })
  return (
    <div className="setup-step">
      <h2 className="setup-step__title">Firmenangaben</h2>
      <p className="setup-step__description">Diese Angaben stehen später auf Rechnungen und Angeboten.</p>
      <SetupField id="company_name" label="Firmenname" required value={form.companyName} error={errors.companyName} onValue={renameCompany} placeholder="z. B. Muster Veranstaltungstechnik GmbH" />
      <SetupField id="company_slug" label="Firmenkürzel" required value={form.slug} error={errors.slug} onValue={slug => change({ slug })} placeholder="z. B. muster-gmbh" />
      <SetupField id="street" label="Straße und Hausnummer" value={form.street} onValue={street => change({ street })} placeholder="z. B. Musterstraße 12" />
      <div className="setup-form__row">
        <SetupField id="zip" label="PLZ" value={form.zip} maxLength={10} onValue={zip => change({ zip })} placeholder="z. B. 80331" />
        <SetupField id="city" label="Ort" value={form.city} onValue={city => change({ city })} placeholder="z. B. München" />
      </div>
      <div className="setup-form__group">
        <label htmlFor="country" className="setup-form__label">Land</label>
        <select id="country" className="setup-form__select" value={form.country} onChange={event => change({ country: event.target.value })}>
          {COUNTRIES.map(([code, label]) => <option key={code} value={code}>{label}</option>)}
        </select>
      </div>
      <div className="setup-form__row">
        <SetupField id="managing_director" label="Geschäftsführung" value={form.managingDirector} onValue={managingDirector => change({ managingDirector })} />
        <SetupField id="vat_id" label="USt-IdNr." value={form.vatId} maxLength={30} onValue={vatId => change({ vatId })} placeholder="z. B. DE123456789" />
      </div>
      <SetupField id="trade_register" label="Handelsregister" value={form.tradeRegister} onValue={tradeRegister => change({ tradeRegister })} placeholder="z. B. HRB 12345, Amtsgericht München" />
    </div>
  )
}
