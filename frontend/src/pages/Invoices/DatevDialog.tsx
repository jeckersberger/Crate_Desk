import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Modal } from '../../components/Modal/Modal'
import { DATEV_CHARTS, datevApi, fiscalYear, type DatevSettings } from '../../services/datev'
import { saveBlobResponse } from '../../services/download'
import { counted, today } from '../../services/finance'
import { DatevDebtors } from './DatevDebtors'
import { DatevSettingsForm } from './DatevSettingsForm'
import { Loaded } from './financeViews'
import { useFinanceAction } from './useFinanceAction'

const views = [['export', 'Export'], ['debtors', 'Debitorennummern'], ['settings', 'Einstellungen']] as const
type View = typeof views[number][0]

function ExportForm({ settings }: { settings: DatevSettings }) {
  const [from, setFrom] = useState(`${today().slice(0, 7)}-01`), [to, setTo] = useState(today())
  const [review, setReview] = useState(0)
  const run = useFinanceAction({
    run: async () => {
      const response = await datevApi.export(from, to)
      saveBlobResponse(response, `EXTF_Buchungsstapel_${from}_${to}.csv`)
      return Number(response.headers['x-datev-review'] ?? 0)
    },
    done: 'Buchungsstapel erstellt', failed: 'DATEV-Export fehlgeschlagen', after: setReview,
  })
  const start = settings.fiscal_year_start_month
  const problem = !from || !to || to < from ? 'Bitte einen gültigen Zeitraum angeben.' : fiscalYear(from, start) !== fiscalYear(to, start) ? 'Ein Export darf nur ein Wirtschaftsjahr umfassen.' : ''
  const change = (set: (value: string) => void) => (event: { target: { value: string } }) => { set(event.target.value); setReview(0) }
  return (
    <form className="module-ui" noValidate onSubmit={event => { event.preventDefault(); if (!problem) run.mutate() }}>
      <p className="module-hint">Buchungsstapel aller abgeschlossenen Rechnungen, Gutschriften und Stornos im Zeitraum, zum Einlesen bei der Steuerberatung. Kunden ohne Debitorennummer erhalten dabei automatisch die nächste freie.</p>
      <div className="module-grid">
        <Input id="datev-from" type="date" label="Von" value={from} onChange={change(setFrom)} />
        <Input id="datev-to" type="date" label="Bis" value={to} onChange={change(setTo)} />
      </div>
      <p className="module-hint">Berater {settings.consultant_number}, Mandant {settings.client_number}, {DATEV_CHARTS[settings.chart_of_accounts]}</p>
      {problem && <div className="module-alert" role="alert">{problem}</div>}
      {review > 0 && <div className="module-alert" role="alert">{counted(review, 'Buchung hat', 'Buchungen haben')} kein eindeutiges Erlöskonto, zum Beispiel wegen 0 % Umsatzsteuer ohne Reverse Charge. Der Buchungstext beginnt mit „PRÜFEN“; bitte die Steuerberatung darauf hinweisen.</div>}
      <div className="module-actions"><button type="submit" className="btn btn--primary" disabled={!!problem || run.isPending}>{run.isPending ? 'Wird erstellt…' : 'Datei herunterladen'}</button></div>
    </form>
  )
}

/** DATEV an einem Ort: Export, Debitorennummern und Angaben der Steuerberatung. */
export function DatevDialog({ onClose }: { onClose: () => void }) {
  const settings = useQuery({ queryKey: ['finance', 'datev-settings'], queryFn: datevApi.settings })
  const [chosen, setChosen] = useState<View>('export')
  return (
    <Modal isOpen onClose={onClose} title="DATEV" size="lg">
      <div className="module-ui finance-ui">
        <Loaded query={settings} failed="DATEV-Einstellungen konnten nicht geladen werden">
          {data => {
            const view = data.configured ? chosen : 'settings'
            return <>
              {data.configured
                ? <div className="module-tabs" role="tablist" aria-label="DATEV-Bereiche">{views.map(([key, label]) => <button key={key} type="button" role="tab" aria-selected={view === key} onClick={() => setChosen(key)}>{label}</button>)}</div>
                : <p className="finance-note">Für den ersten Export werden Berater- und Mandantennummer benötigt. Beide nennt Ihnen Ihre Steuerberatung.</p>}
              {view === 'export' && <ExportForm settings={data} />}
              {view === 'debtors' && <DatevDebtors accountLength={data.account_length} />}
              {view === 'settings' && <DatevSettingsForm key={JSON.stringify(data)} settings={data} />}
            </>
          }}
        </Loaded>
      </div>
    </Modal>
  )
}
