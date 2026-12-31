import { transportApi } from '../../services/transport'
import type { PackingImport } from '../../types/transport'
import { useTransportMutation } from './useTransport'

const positions = (count: number) => count === 1 ? '1 Position' : `${count} Positionen`

function Names({ title, entries }: { title: string; entries: string[] }) {
  if (!entries.length) return null
  return <div>{title}<ul>{entries.map((entry, index) => <li key={index}>{entry}</li>)}</ul></div>
}

function Result({ result }: { result: PackingImport }) {
  if (!result.packlists) return <p role="status" className="transport-notice">Zu diesem Projekt gibt es noch keine Packliste.</p>
  if (!result.positions) return <p role="status" className="transport-notice">Die Packliste enthält keine Positionen zum Verladen.</p>
  const name = (item: PackingImport['added'][number]) => item.equipment_name || 'Gerät ohne Namen'
  const covered = result.positions - result.added.length - result.existing - result.missing.length
  return (
    <div role="status" className="transport-notice" aria-label="Ergebnis der Übernahme">
      <div>{positions(result.added.length)} übernommen{result.existing > 0 && `, ${positions(result.existing)} bereits geladen`}{covered > 0 && `, ${positions(covered)} vollständig auf anderen Touren`}.</div>
      <Names title="Abgezogen, weil andere Touren dieses Projekts es schon geladen haben:" entries={result.elsewhere.map(item => `${item.name}: Packliste ${item.planned}, andere Touren ${item.loaded}, hier noch ${item.remaining}`)} />
      <Names title="Menge weicht von der Packliste ab:" entries={result.differing.map(item => `${item.name}: geladen ${item.loaded}, Packliste ${item.planned}${item.elsewhere ? `, andere Touren ${item.elsewhere}` : ''}`)} />
      <Names title="Gewicht fehlt:" entries={result.added.filter(item => item.weight_kg === null).map(name)} />
      <Names title="Volumen fehlt:" entries={result.added.filter(item => item.volume_m3 === null).map(name)} />
      <Names title="Nicht übernommen, Gerät ist im Bestand nicht mehr vorhanden:" entries={result.missing} />
      {result.unconfirmed > 0 && <div>Bei {positions(result.unconfirmed)} ist die Menge im Lager noch nicht abgeglichen.</div>}
    </div>
  )
}

/** Übernimmt die Packlisten des Projekts als Ladung und nennt, was fehlt oder abweicht. */
export function PacklistImport({ tourId, projectId }: { tourId: string; projectId: string }) {
  const run = useTransportMutation(() => transportApi.importPacklist(tourId, projectId), result => result.added.length ? 'Packliste übernommen' : '')
  return (
    <div className="packlist-import">
      <button type="button" className="btn btn--secondary" disabled={run.isPending} onClick={() => run.mutate()}>
        {run.isPending ? 'Packliste wird übernommen…' : 'Packliste übernehmen'}
      </button>
      {run.data && !run.isPending && <Result result={run.data} />}
    </div>
  )
}
