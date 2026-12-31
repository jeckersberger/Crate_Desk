import { useState } from 'react'
import { Link } from 'react-router-dom'
import { Modal } from '../../../components/Modal/Modal'
import { getEquipment } from '../../../services/maintenance'
import { EquipmentPicker } from '../EquipmentPicker'
import { formatDay, formatNumber, Pager, ResultBadge, Tabs } from '../maintenanceViews'
import { groupOf, type Group, type ImportDevice, type ImportRow } from './useECheckImport'

const PER_PAGE = 50
const GROUPS: ReadonlyArray<[Group, string]> = [['check', 'Zu prüfen'], ['ready', 'Bereit'], ['known', 'Schon vorhanden'], ['saved', 'Übernommen']]

function problemOf(row: ImportRow): string {
  if (row.problem) return row.problem
  if (!row.device) return row.candidates.length ? 'Mehrere Geräte haben diese Nummer.' : 'Kein Gerät mit dieser Nummer gefunden.'
  if (row.outcome?.message) return row.outcome.message
  if (row.outcome?.sameDay) return 'Für diesen Tag gibt es schon ein anderes Protokoll.'
  return row.outcome ? '' : 'Noch nicht geprüft.'
}

function Values({ row }: { row: ImportRow }) {
  const test = row.test
  if (!test) return <>—</>
  const values = ([['Schutzleiter', test.protection_conductor_resistance, 'Ohm'], ['Isolation', test.insulation_resistance, 'MOhm'], ['Ableitstrom', test.leakage_current, 'mA']] as const).filter(([, value]) => value !== undefined)
  return values.length ? <>{values.map(([label, value, unit]) => <div key={label}>{label}: {formatNumber(value!)} {unit}</div>)}</> : <>Keine Messwerte</>
}

function DeviceChoice({ row, onChoose, onClose }: { row: ImportRow; onChoose: (device: ImportDevice) => void; onClose: () => void }) {
  const [id, setId] = useState(''), [busy, setBusy] = useState(false), [error, setError] = useState('')
  const pick = async () => {
    setBusy(true); setError('')
    try { onChoose(await getEquipment(id)) } catch { setError('Das Gerät konnte nicht geladen werden.'); setBusy(false) }
  }
  return (
    <Modal isOpen onClose={onClose} title={`Gerät für „${row.code || row.serial}“`}>
      <div className="module-ui">
        <p className="module-hint">Die Auswahl gilt für alle Zeilen mit dieser Nummer.</p>
        {row.candidates.map(item => <button key={item.id} type="button" className="btn btn--secondary echeck-candidate" onClick={() => onChoose(item)}>{item.name}<small>{item.detail}</small></button>)}
        <EquipmentPicker label="Gerät" value={id} onChange={setId} error={error || undefined} />
        <div className="module-actions"><button type="button" className="btn btn--primary" disabled={!id || busy} onClick={() => void pick()}>Gerät übernehmen</button></div>
      </div>
    </Modal>
  )
}

export function ImportPreview({ rows, busy, onChoose, onAllow }: { rows: ImportRow[]; busy: boolean; onChoose: (row: ImportRow, device: ImportDevice) => void; onAllow: (line: number, allowed: boolean) => void }) {
  const [wanted, setGroup] = useState<Group | null>(null), [page, setPage] = useState(1), [choosing, setChoosing] = useState<ImportRow | null>(null)
  const counts = Object.fromEntries(GROUPS.map(([group]) => [group, rows.filter(row => groupOf(row) === group).length])) as Record<Group, number>
  const shown = GROUPS.filter(([group]) => counts[group])
  const group = wanted && counts[wanted] ? wanted : shown[0]?.[0]
  if (!group) return null
  const items = rows.filter(row => groupOf(row) === group), last = Math.max(1, Math.ceil(items.length / PER_PAGE)), current = Math.min(page, last)
  return (
    <>
      <Tabs label="Zeilen der Datei" tabs={shown.map(([value, label]) => [value, `${label} (${counts[value]})`] as [Group, string])} active={group} onChange={value => { setGroup(value); setPage(1) }} />
      <div className="module-table-wrap">
        <table className="module-table">
          <thead><tr><th>Gerät</th><th>Hinweis</th><th>Prüfdatum</th><th>Ergebnis</th><th>Messwerte</th></tr></thead>
          <tbody>{items.slice((current - 1) * PER_PAGE, current * PER_PAGE).map(row => (
            <tr key={row.line}>
              <td>{row.device ? <Link to={`/equipment/${row.device.id}`} target="_blank">{row.device.name}</Link> : 'Nicht zugeordnet'}<small>{[`Zeile ${row.line}`, row.code, row.serial].filter(Boolean).join(' · ')}</small></td>
              <td className="echeck-hint">
                {group === 'check' && <div className="is-warning">{problemOf(row)}</div>}
                {row.outcome?.hold && <div className="is-warning">Für den Verleih gesperrt</div>}
                {row.outcome?.later && group !== 'known' && <small>Das Gerät wurde danach schon wieder geprüft.</small>}
                {!row.problem && !row.device && <button type="button" className="btn btn--sm btn--secondary" disabled={busy} onClick={() => setChoosing(row)}>Gerät wählen</button>}
                {row.outcome?.status === 'ready' && row.outcome.sameDay && <label className="maintenance-check"><input type="checkbox" disabled={busy} checked={row.allowed} onChange={event => onAllow(row.line, event.target.checked)} /><span>Trotzdem übernehmen</span></label>}
              </td>
              <td>{row.day ? formatDay(row.day) : '—'}{row.test?.next_check_date && <small>{`Nächste: ${formatDay(row.test.next_check_date)}`}</small>}</td>
              <td>{row.outcome?.result ? <ResultBadge result={row.outcome.result} /> : row.test ? <ResultBadge result={row.test.result} /> : '—'}{row.test && <small>{row.test.performed_by}</small>}</td>
              <td><Values row={row} /></td>
            </tr>
          ))}</tbody>
        </table>
      </div>
      <Pager page={{ items, total: items.length, page: current, perPage: PER_PAGE }} onChange={setPage} />
      {choosing && <DeviceChoice row={choosing} onClose={() => setChoosing(null)} onChoose={device => { onChoose(choosing, device); setChoosing(null) }} />}
    </>
  )
}
