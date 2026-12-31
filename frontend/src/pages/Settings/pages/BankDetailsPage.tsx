import { asObject, asText } from '../configObject'
import { ibanProblem } from '../iban'
import { SaveFooter, SettingPage } from '../SettingPage'
import { useSetting } from '../useSetting'
import '../Settings.scss'

interface BankDetails { account_holder: string; iban: string; bic: string; bank_name: string }
const compact = (value: string) => value.replace(/\s/g, '').toUpperCase()

export default function BankDetailsPage() {
  const setting = useSetting<BankDetails>('finance.bank_details', raw => {
    const value = asObject(raw)
    return { account_holder: asText(value.account_holder), iban: asText(value.iban), bic: asText(value.bic), bank_name: asText(value.bank_name) }
  }, form => ({ account_holder: form.account_holder.trim(), iban: compact(form.iban), bic: compact(form.bic), bank_name: form.bank_name.trim() }))
  const { form, change, save, loading, loadError, reload } = setting
  const bicValid = !form || !compact(form.bic) || /^[A-Z]{6}[A-Z0-9]{2}([A-Z0-9]{3})?$/.test(compact(form.bic))
  const problem = (form && ibanProblem(form.iban)) || (bicValid ? '' : 'Die BIC hat 8 oder 11 Zeichen.')
  const field = (key: keyof BankDetails, label: string, full = false) => form && (
    <div className={`sp-field${full ? ' sp-full' : ''}`}>
      <label className="sp-label" htmlFor={`bank-${key}`}>{label}</label>
      <input id={`bank-${key}`} className="sp-input" value={form[key]} onChange={event => change({ ...form, [key]: event.target.value })} />
    </div>
  )
  return (
    <SettingPage title="Bankdaten" intro="Diese Bankverbindung steht auf Ihren Rechnungen." loading={loading} loadError={loadError} reload={reload}>
      {form && <>
        <div className="sp-card"><div className="sp-grid">
          {field('account_holder', 'Kontoinhaber', true)}
          {field('iban', 'IBAN', true)}
          {field('bic', 'BIC')}
          {field('bank_name', 'Bank')}
        </div></div>
        <SaveFooter save={save} problem={problem} onSave={() => save.mutate(form)} />
      </>}
    </SettingPage>
  )
}
