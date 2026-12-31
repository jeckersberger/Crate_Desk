import { useState } from 'react'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { DATEV_CHARTS, datevApi, debtorRange, rescaleAccount, type DatevChart, type DatevSettings } from '../../services/datev'
import { useFinanceAction } from './useFinanceAction'

const months = ['Januar', 'Februar', 'März', 'April', 'Mai', 'Juni', 'Juli', 'August', 'September', 'Oktober', 'November', 'Dezember']
const lengths = [4, 5, 6, 7, 8]
const whole = (value: string) => /^\d{1,9}$/.test(value.trim()) ? Number(value) : -1

/** Angaben der Steuerberatung; ohne sie erzeugt der Dienst keinen Buchungsstapel. */
export function DatevSettingsForm({ settings }: { settings: DatevSettings }) {
  const [consultant, setConsultant] = useState(settings.consultant_number ? String(settings.consultant_number) : '')
  const [client, setClient] = useState(settings.client_number ? String(settings.client_number) : '')
  const [month, setMonth] = useState(settings.fiscal_year_start_month), [length, setLength] = useState(settings.account_length)
  const [chart, setChart] = useState<DatevChart>(settings.chart_of_accounts)
  const [collective, setCollective] = useState(String(settings.collective_account)), [next, setNext] = useState(String(settings.next_account))
  const [problem, setProblem] = useState('')
  const save = useFinanceAction({ run: datevApi.saveSettings, done: 'DATEV-Einstellungen gespeichert', failed: 'DATEV-Einstellungen konnten nicht gespeichert werden' })
  const { first, last } = debtorRange(length)

  const changeLength = (value: number) => {
    const rescale = (text: string) => whole(text) < 0 ? text : String(rescaleAccount(whole(text), length, value))
    setCollective(rescale); setNext(rescale); setLength(value)
  }
  const submit = () => {
    const consultantNumber = whole(consultant), clientNumber = whole(client), collectiveAccount = whole(collective), nextAccount = whole(next)
    if (consultantNumber < 1001 || consultantNumber > 9_999_999) return setProblem('Die Beraternummer muss zwischen 1001 und 9999999 liegen.')
    if (clientNumber < 1 || clientNumber > 99_999) return setProblem('Die Mandantennummer muss zwischen 1 und 99999 liegen.')
    if ([collectiveAccount, nextAccount].some(account => account < first || account > last)) return setProblem(`Sammelkonto und nächste Debitorennummer müssen zwischen ${first} und ${last} liegen.`)
    setProblem('')
    // Nur eine bewusst geänderte Nummer senden, sonst könnte ein Export in der Zwischenzeit überschrieben werden.
    const changedNext = nextAccount !== rescaleAccount(settings.next_account, settings.account_length, length)
    save.mutate({
      consultant_number: consultantNumber, client_number: clientNumber, fiscal_year_start_month: month, account_length: length,
      chart_of_accounts: chart, collective_account: collectiveAccount, ...(changedNext && { next_account: nextAccount }),
    })
  }
  return (
    <form className="module-ui" noValidate onSubmit={event => { event.preventDefault(); submit() }}>
      <div className="module-grid">
        <Input id="datev-consultant" label="Beraternummer" inputMode="numeric" value={consultant} onChange={event => setConsultant(event.target.value)} />
        <Input id="datev-client" label="Mandantennummer" inputMode="numeric" value={client} onChange={event => setClient(event.target.value)} />
        <Select id="datev-chart" label="Kontenrahmen" value={chart} options={Object.entries(DATEV_CHARTS).map(([value, label]) => ({ value, label }))} onChange={event => setChart(event.target.value === 'skr04' ? 'skr04' : 'skr03')} />
        <Select id="datev-month" label="Wirtschaftsjahr beginnt am 1." value={String(month)} options={months.map((label, index) => ({ value: String(index + 1), label }))} onChange={event => setMonth(Number(event.target.value))} />
        <Select id="datev-length" label="Länge der Sachkonten" value={String(length)} options={lengths.map(value => ({ value: String(value), label: `${value} Stellen` }))} onChange={event => changeLength(Number(event.target.value))} />
        <Input id="datev-collective" label="Sammelkonto" inputMode="numeric" helperText="Für Rechnungen ohne Kunden aus dem Kundenstamm" value={collective} onChange={event => setCollective(event.target.value)} />
        <Input id="datev-next" label="Nächste Debitorennummer" inputMode="numeric" helperText="Für neue Kunden; vergebene Nummern werden übersprungen" value={next} onChange={event => setNext(event.target.value)} />
      </div>
      {settings.configured && length !== settings.account_length && <p className="finance-note">Vorhandene Debitorennummern werden beim Speichern auf {length + 1} Stellen angepasst.</p>}
      {problem && <div className="module-alert" role="alert">{problem}</div>}
      <div className="module-actions"><button type="submit" className="btn btn--primary" disabled={save.isPending}>{save.isPending ? 'Wird gespeichert…' : 'Einstellungen speichern'}</button></div>
    </form>
  )
}
