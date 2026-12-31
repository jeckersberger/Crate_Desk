import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { PERIODS, type Period, type useReportPeriod } from './reportPeriod'

export function PeriodFilter({ state: { period, range, valid, change } }: { state: ReturnType<typeof useReportPeriod> }) {
  return (
    <>
      <div className="module-filters">
        <Select id="report-period" label="Zeitraum" value={period} options={PERIODS.map(([value, label]) => ({ value, label }))} onChange={event => change(event.target.value as Period)} />
        {period === 'custom' && <>
          <Input id="report-from" type="date" label="Von" value={range.from} onChange={event => event.target.value && change(period, { ...range, from: event.target.value })} />
          <Input id="report-to" type="date" label="Bis" value={range.to} onChange={event => event.target.value && change(period, { ...range, to: event.target.value })} />
        </>}
      </div>
      {!valid && <div className="module-alert" role="alert">Das Ende darf nicht vor dem Anfang liegen.</div>}
    </>
  )
}
