import { useQuery } from '@tanstack/react-query'
import { conditionApi } from '../../services/condition'
import { CleaningList } from '../Warehouse/CleaningList'
import '../../styles/modulePage.scss'

/** Hinweis in der Geräteansicht, solange etwas auf die Reinigung wartet. */
export function CleaningCard({ equipmentId }: { equipmentId: string }) {
  const { data } = useQuery({ queryKey: ['equipment-cleaning', equipmentId], queryFn: () => conditionApi.cleaning(equipmentId) })
  if (!data?.length) return null
  return (
    <section className="detail-card module-ui" aria-label="Reinigung">
      <h2 className="detail-card__title">Reinigung offen</h2>
      <p className="module-hint">Vor der nächsten Ausgabe bitte reinigen und hier melden.</p>
      <CleaningList rows={data} named={false} />
    </section>
  )
}
