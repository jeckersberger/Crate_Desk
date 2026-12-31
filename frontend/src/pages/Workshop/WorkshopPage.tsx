import { useState } from 'react'
import { Link } from 'react-router-dom'
import { Modal } from '../../components/Modal/Modal'
import { usePermissions } from '../../services/roles'
import { ECheckSection } from '../Maintenance/ECheckSection'
import { LockList } from '../Maintenance/LockList'
import { PageHead, Stat, Tabs } from '../Maintenance/maintenanceViews'
import { PlanSection } from '../Maintenance/PlanSection'
import { TaskForm } from '../Maintenance/TaskForm'
import { TaskSection } from '../Maintenance/TaskTable'
import { useDashboard } from '../Maintenance/useMaintenance'
import { OpenDamages } from './OpenDamages'
import '../../styles/modulePage.scss'
import '../Maintenance/Maintenance.scss'

type Tab = 'repairs' | 'plans' | 'echecks'

export default function WorkshopPage() {
  const [tab, setTab] = useState<Tab>('repairs')
  const [reporting, setReporting] = useState(false)
  const { manage } = usePermissions()
  const stats = useDashboard().data?.stats
  return (
    <div className="module-ui">
      <PageHead title="Werkstatt" hint="Reparaturen, Wartungspläne und E-Checks">
        <Link className="btn btn--secondary" to="/inventory">Zur Inventur</Link>
        {manage && <button type="button" className="btn btn--primary" onClick={() => setReporting(true)}>Reparatur melden</button>}
      </PageHead>
      <div className="module-stats">
        <Stat label="Wartende Reparaturen" value={stats?.repairs_pending} />
        <Stat label="Reparaturen in Arbeit" value={stats?.repairs_in_progress} />
        <Stat label="Fällige Wartungspläne" value={stats?.plans_due} warn />
        <Stat label="Überfällige E-Checks" value={stats?.tests_overdue} warn />
      </div>
      <OpenDamages />
      <LockList />
      <Tabs label="Bereiche" tabs={[['repairs', 'Reparaturen'], ['plans', 'Wartungspläne'], ['echecks', 'E-Checks']]} active={tab} onChange={setTab} />
      {tab === 'repairs' && <TaskSection type="repair" searchLabel="Reparaturen durchsuchen" />}
      {tab === 'plans' && <PlanSection />}
      {tab === 'echecks' && <ECheckSection />}
      <Modal isOpen={reporting} onClose={() => setReporting(false)} title="Reparatur melden" size="lg">
        <TaskForm type="repair" onSaved={() => setReporting(false)} onCancel={() => setReporting(false)} />
      </Modal>
    </div>
  )
}
