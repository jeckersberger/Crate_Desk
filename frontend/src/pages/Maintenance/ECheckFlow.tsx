import { useState } from 'react'
import type { ElectricalTest } from '../../types/maintenance'
import { ECheckForm } from './ECheckForm'
import { ECheckTable } from './ECheckTable'
import { EquipmentLockPanel } from './EquipmentLockPanel'
import { Alert } from './maintenanceViews'
import { useDashboard, useEquipment } from './useMaintenance'

/** Prüfung erfassen und danach das gespeicherte Protokoll zeigen; dazu die Verleihsperren des Geräts. */
export function ECheckFlow({ equipmentId, onClose }: { equipmentId?: string; onClose: () => void }) {
  const [saved, setSaved] = useState<ElectricalTest>()
  const equipment = useEquipment(saved ? [saved.equipment_id] : [])
  const locks = useDashboard().data?.locks ?? []
  if (!saved) return <ECheckForm equipmentId={equipmentId} onSaved={setSaved} onCancel={onClose} />
  return (
    <div className="module-ui">
      {saved.result === 'failed'
        ? <Alert>Der E-Check wurde als „Nicht bestanden“ gespeichert und das Gerät für den Verleih gesperrt.</Alert>
        : saved.result === 'conditional'
        ? <Alert>Der E-Check ist nur „Bedingt bestanden“ und sperrt das Gerät nicht. Auflagen: {saved.notes}</Alert>
        : <p role="status">Das Prüfprotokoll wurde gespeichert.</p>}
      <ECheckTable tests={[saved]} name={equipment.name} />
      {(saved.result === 'failed' || locks.some(lock => lock.equipment_id === saved.equipment_id)) && <EquipmentLockPanel equipmentId={saved.equipment_id} />}
      <div className="module-actions">
        <button type="button" className="btn btn--secondary" onClick={() => setSaved(undefined)}>Weitere Prüfung erfassen</button>
        <button type="button" className="btn btn--primary" onClick={onClose}>Fertig</button>
      </div>
    </div>
  )
}
