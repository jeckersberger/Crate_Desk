import { useQuery } from '@tanstack/react-query'
import { loadOpenDamages } from '../../services/damagedReturns'
import { DamageRepairOffers } from '../Equipment/DamageRepairOffer'
import { Card, QueryNotice } from '../Maintenance/maintenanceViews'

/** Schäden aus Rücknahme und Lager, um die sich noch niemand kümmert. */
export function OpenDamages() {
  const damages = useQuery({ queryKey: ['equipment', 'damages'], queryFn: loadOpenDamages, staleTime: 30_000 })
  return (
    <>
      <QueryNotice query={damages} what="Gemeldete Schäden" />
      {!!damages.data?.length && (
        <Card title="Gemeldete Schäden ohne Auftrag">
          <DamageRepairOffers damages={damages.data} />
        </Card>
      )}
    </>
  )
}
