import { formatQuantity } from '../../services/finance'
import { spanText } from '../../utils/berlinTime'
import { rentalPeriod } from '../Federation/rentalPeriod'
import type { ProjectCreation } from '../../types/projectCreation'
import '../../styles/modulePage.scss'

/** Zeigt, was angelegt wurde und welches Material fehlt. */
export function CreationResult({ result }: { result: ProjectCreation }) {
  const skipped = result.packlists.reduce((sum, list) => sum + list.skipped, 0)
  return (
    <div className="module-ui">
      <p role="status"><strong>{result.project.name}</strong> {result.created ? 'wurde angelegt' : 'war bereits angelegt'}.</p>
      <dl className="module-facts">
        <div><dt>Verbindlich reserviert</dt><dd>{result.reservations.length === 1 ? '1 Position' : `${result.reservations.length} Positionen`}</dd></div>
        <div><dt>Packlisten</dt><dd>{result.packlists.length === 0 ? 'Keine' : result.packlists.map(list => `${list.name} (${list.items} Positionen)`).join(', ')}</dd></div>
      </dl>
      {skipped > 0 && <p className="module-hint">{skipped} Packpositionen fehlen, weil das Material nicht reserviert werden konnte.</p>}
      {result.shortages.length > 0 && (
        <>
          <div className="module-alert" role="alert">Nicht alles ist verfügbar. Die folgenden Positionen sind nicht reserviert.</div>
          <div className="module-table-wrap">
            <table className="module-table">
              <thead><tr><th>Gerät</th><th>Zeitraum</th><th className="is-number">Benötigt</th><th className="is-number">Verfügbar</th><th className="is-number">Fehlmenge</th><th>Hinweis</th></tr></thead>
              <tbody>
                {result.shortages.map((item, index) => (
                  <tr key={item.reservation_id ?? `${item.equipment_id}-${index}`}>
                    <td>{item.equipment_name || 'Unbekanntes Gerät'}</td>
                    <td>{item.starts_at && item.ends_at ? spanText(item.starts_at, item.ends_at) : rentalPeriod(item)}</td>
                    <td className="is-number">{item.quantity}</td>
                    <td className="is-number">{item.available ?? '—'}</td>
                    <td className="is-number">{item.missing ?? '—'}</td>
                    <td>{item.message}<small>{item.reservation_id ? 'Als offener Bedarf im Projekt angelegt.' : 'Nicht im Projekt angelegt.'}</small></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
      {result.unmatched_positions.length > 0 && (
        <div>
          <p>Ohne Gerät im Bestand, in den Projektnotizen vermerkt:</p>
          <ul>{result.unmatched_positions.map((item, index) => <li key={index}>{formatQuantity(item.quantity)} {item.unit} {item.description}</li>)}</ul>
        </div>
      )}
    </div>
  )
}
