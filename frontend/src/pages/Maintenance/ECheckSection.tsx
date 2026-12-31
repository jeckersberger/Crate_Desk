import { useState } from 'react'
import { Link } from 'react-router-dom'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Modal } from '../../components/Modal/Modal'
import { maintenanceApi } from '../../services/maintenance'
import { usePermissions } from '../../services/roles'
import { ECheckFlow } from './ECheckFlow'
import { ECheckTable } from './ECheckTable'
import { EquipmentPicker } from './EquipmentPicker'
import { Pager, QueryNotice } from './maintenanceViews'
import { useEquipment } from './useMaintenance'

export function ECheckSection() {
  const { manage } = usePermissions()
  const [equipmentId, setEquipmentId] = useState('')
  const [page, setPage] = useState(1)
  const [creating, setCreating] = useState(false)
  const tests = useQuery({
    queryKey: ['maintenance', 'tests', equipmentId, page], queryFn: ({ signal }) => maintenanceApi.listTests(page, equipmentId, signal),
    placeholderData: keepPreviousData, staleTime: 30_000,
  })
  const items = tests.data?.items ?? []
  const equipment = useEquipment(items.map(test => test.equipment_id))
  return (
    <>
      {manage && <div className="module-actions">
        <button type="button" className="btn btn--primary" onClick={() => setCreating(true)}>E-Check erfassen</button>
        <Link className="btn btn--secondary" to="/maintenance/import-echeck">Aus Messgerät importieren</Link>
      </div>}
      <EquipmentPicker label="Protokolle filtern nach Gerät" placeholder="Alle Geräte" value={equipmentId} onChange={value => { setEquipmentId(value); setPage(1) }} />
      <QueryNotice query={tests} what="E-Checks" />
      {tests.data && !items.length && <p className="module-hint">{equipmentId ? 'Für dieses Gerät ist kein E-Check gespeichert.' : 'Noch keine E-Checks gespeichert.'}</p>}
      {items.length > 0 && <ECheckTable tests={items} name={equipment.name} />}
      {tests.data && <Pager page={tests.data} onChange={setPage} />}
      <Modal isOpen={creating} onClose={() => setCreating(false)} title="E-Check erfassen" size="lg">
        <ECheckFlow equipmentId={equipmentId} onClose={() => setCreating(false)} />
      </Modal>
    </>
  )
}
