import { Link } from 'react-router-dom'
import { STANDARD_LABELS } from '../../services/maintenance'
import type { ElectricalTest } from '../../types/maintenance'
import { formatDay, formatNumber, ResultBadge } from './maintenanceViews'
import { printTestReport, printTestSticker } from './maintenancePrint'

function Check({ label, ok }: { label: string; ok: boolean | null }) {
  return <div className={ok === false ? 'is-warning' : undefined}>{label}: {ok === null ? 'nicht erfasst' : ok ? 'in Ordnung' : 'nicht in Ordnung'}</div>
}

function Measurements({ test }: { test: ElectricalTest }) {
  const rows = ([
    ['Schutzleiter', test.protection_conductor_resistance, 'Ohm'], ['Isolation', test.insulation_resistance, 'MOhm'], ['Ableitstrom', test.leakage_current, 'mA'],
  ] as const).filter(([, value]) => value !== null)
  if (!rows.length) return <>Keine Messwerte</>
  return (
    <>
      {rows.map(([label, value, unit]) => <div key={label}>{label}: {formatNumber(value!)} {unit}</div>)}
      {test.protection_conductor_limit !== null && <small>Eigener Schutzleiter-Grenzwert {formatNumber(test.protection_conductor_limit)} Ohm: {test.limit_reason}</small>}
    </>
  )
}

/** Protokollierte E-Checks. Braucht als Umgebung die Klasse .module-ui. */
export function ECheckTable({ tests, name, showEquipment = true }: { tests: ElectricalTest[]; name: (equipmentId: string) => string; showEquipment?: boolean }) {
  return (
    <div className="module-table-wrap">
      <table className="module-table">
        <thead><tr>{showEquipment && <th>Gerät</th>}<th>Prüfdatum</th><th>Ergebnis</th><th>Prüfungen</th><th>Messwerte</th><th>Prüfer</th><th>Drucken</th></tr></thead>
        <tbody>
          {tests.map(test => (
            <tr key={test.id}>
              {showEquipment && <td><Link to={`/equipment/${test.equipment_id}`}>{name(test.equipment_id)}</Link></td>}
              <td>{formatDay(test.check_date)}<small>{test.next_check_date ? `Nächste: ${formatDay(test.next_check_date)}` : 'Kein Folgetermin'}</small></td>
              <td><ResultBadge result={test.result} />{test.notes && <small>{test.notes}</small>}</td>
              <td>
                <Check label="Sicht" ok={test.visual_inspection_ok} /><Check label="Funktion" ok={test.functional_test_ok} />
                <small>{test.test_standard ? STANDARD_LABELS[test.test_standard] : 'Norm nicht erfasst'}</small>
              </td>
              <td><Measurements test={test} /></td>
              <td>{test.performed_by || 'Nicht erfasst'}{test.measuring_device && <small>{test.measuring_device}</small>}</td>
              <td>
                <button type="button" className="btn btn--sm btn--secondary" onClick={() => printTestReport(test, name(test.equipment_id))}>Protokoll</button>{' '}
                {(test.result === 'passed' || test.result === 'conditional') &&
                  <button type="button" className="btn btn--sm btn--secondary" onClick={() => printTestSticker(test, name(test.equipment_id))}>Prüfplakette</button>}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
