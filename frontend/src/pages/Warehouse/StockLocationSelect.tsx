import { useQuery } from '@tanstack/react-query'
import { locationCatalog, locationStock } from '../../services/locationStock'
import { useAuthStore } from '../../stores/authStore'
import { rentalError } from '../../services/projectRental'
export function StockLocationSelect({ equipmentId, kind, value, onChange }: { equipmentId: string; kind: 'checkout' | 'checkin' | 'repair'; value: string; onChange: (id: string) => void }) {
  const session = useAuthStore(s => s.sessionId)
  const data = useQuery({ queryKey: ['location-selector', session, equipmentId, kind], queryFn: async () => {
    const [catalog, stock] = await Promise.all([locationCatalog(), locationStock.snapshot(equipmentId)])
    return { catalog, stock }
  }, staleTime: 0, retry: false })
  const label = kind === 'checkout' ? 'Ausgabe aus Lagerort' : kind === 'repair' ? 'Reparatur aus Lagerort' : 'Rückgabe nach Lagerort'
  const stock = data.data?.stock
  const amount = (id: string) => id ? stock?.locations.find(r => r.location_id === id)?.[kind === 'repair' ? 'quantity_blocked' : 'quantity_available'] || 0 : stock?.[kind === 'repair' ? 'unassigned_blocked' : 'unassigned_available'] || 0
  return <label>{label}<select aria-label={label} required value={value} onChange={e => onChange(e.target.value)} disabled={!data.data || !!data.error || data.isFetching}>
    <option value="" disabled>{data.isLoading ? 'Lagerorte werden geladen…' : 'Bitte Lagerort auswählen'}</option>
    {stock && <><option value="unassigned" disabled={kind !== 'checkin' && amount('') === 0}>Nicht zugeordnet{kind !== 'checkin' ? ` · ${amount('')}` : ''}</option>{data.data?.catalog.map(l => <option key={l.id} value={l.id} disabled={kind === 'checkin' ? !l.is_active : amount(l.id) === 0}>{l.code}{!l.is_active && ' · inaktiv'}{kind !== 'checkin' ? ` · ${amount(l.id)}` : ''}</option>)}</>}
  </select>{data.error && <span role="alert">{rentalError(data.error)}</span>}</label>
}
