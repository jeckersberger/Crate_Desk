import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { api } from '../../services/api'
import { captureAuthSession } from '../../services/authSession'
import { record, unwrapStock } from '../../types/equipmentStock'
import { rentalError } from '../../services/projectRental'
export function LegacyTransfers({ session }: { session: string }) {
  const [open, setOpen] = useState(false)
  const data = useQuery({ queryKey: ['legacy-transfers', session], enabled: open, retry: false, queryFn: async () => {
    const s = captureAuthSession(), v = unwrapStock((await api.get('/api/v1/warehouse/transfers', { authSession: s })).data)
    if (!Array.isArray(v) || v.some(r => !record(r) || typeof r.id !== 'string' || r.tenant_id !== s.tenantId || typeof r.status !== 'string')) throw new Error('Ältere Transferpläne konnten nicht gelesen werden.')
    return v as { id: string; status: string; notes?: string; source_warehouse_id: string; target_warehouse_id: string }[]
  } })
  return <details className="countPanel countNoPrint" onToggle={e => setOpen(e.currentTarget.open)}><summary>Ältere Transferpläne (nur lesbar)</summary><p>Diese Altpläne belegen keinen Versand oder Wareneingang an einem verbindlichen Lagerort. Ihre alten Statusangaben bestätigen keine physische Bestandsbuchung.</p>{data.isLoading && <p>Altpläne werden geladen…</p>}{data.error && <p role="alert">{rentalError(data.error)}</p>}{data.data?.length === 0 && <p>Keine älteren Transferpläne vorhanden.</p>}<div className="countTable"><table><thead><tr><th>Plan</th><th>Quelle</th><th>Ziel</th><th>Alter Status</th></tr></thead><tbody>{data.data?.map(r => <tr key={r.id}><td>{r.notes || 'Ohne Bezeichnung'}</td><td>{r.source_warehouse_id}</td><td>{r.target_warehouse_id}</td><td>{r.status}</td></tr>)}</tbody></table></div></details>
}
