import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import EmptyState from '../../components/EmptyState/EmptyState'
import { conditionApi } from '../../services/condition'
import { wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import { CleaningList } from './CleaningList'
import '../../styles/modulePage.scss'

export default function CleaningPage() {
  const { manage } = usePermissions()
  const rows = useQuery({ queryKey: ['equipment-cleaning'], queryFn: () => conditionApi.cleaning() })
  return (
    <div className="module-ui">
      <div className="module-head"><div>
        <h1>Reinigung</h1>
        <p className="module-hint">Hier steht, was zurück ist und vor der nächsten Ausgabe noch gereinigt werden muss. Eingeplant werden kann es trotzdem schon.</p>
      </div></div>
      {rows.error ? <p className="module-alert" role="alert">{wireError(rows.error)}</p> : !rows.data ? <p>Wird geladen…</p> : rows.data.length
        ? <CleaningList rows={rows.data} />
        : <EmptyState title="Alles sauber" description="Zurzeit wartet nichts auf die Reinigung." />}
      {manage && <p className="module-hint">Welche Kategorien nach der Rückgabe gereinigt werden, legen Sie unter <Link to="/settings/categories">Einstellungen → Kategorien</Link> fest.</p>}
    </div>
  )
}
