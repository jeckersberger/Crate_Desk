import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { usePermissions } from '../../services/roles'
import { ECheckSection } from './ECheckSection'
import { LockList } from './LockList'
import { PageHead, Stat, Tabs } from './maintenanceViews'
import { PlanSection } from './PlanSection'
import { TaskSection } from './TaskTable'
import { useDashboard } from './useMaintenance'
import '../../styles/modulePage.scss'
import './Maintenance.scss'

type Tab = 'tasks' | 'plans' | 'echecks'

export default function MaintenancePage() {
  const [params] = useSearchParams()
  const [tab, setTab] = useState<Tab>(params.get('tab') === 'echecks' ? 'echecks' : 'tasks')
  const { manage } = usePermissions()
  const stats = useDashboard().data?.stats
  return (
    <div className="module-ui">
      <PageHead title="Wartung und Prüfungen" hint="Aufgaben, Wartungspläne und elektrische Prüfungen">
        {manage && <Link className="btn btn--primary" to="/maintenance/new-task">Aufgabe anlegen</Link>}
        {manage && <Link className="btn btn--secondary" to="/maintenance/new-echeck">E-Check erfassen</Link>}
      </PageHead>
      <div className="module-stats">
        <Stat label="Offene Aufgaben" value={stats?.tasks_open} />
        <Stat label="Überfällige Aufgaben" value={stats?.tasks_overdue} warn />
        <Stat label="Aktive Wartungspläne" value={stats?.active_plans} />
        <Stat label="E-Checks diesen Monat" value={stats?.tests_this_month} />
        <Stat label="Überfällige E-Checks" value={stats?.tests_overdue} warn />
      </div>
      <LockList />
      <Tabs label="Bereiche" tabs={[['tasks', 'Aufgaben'], ['plans', 'Wartungspläne'], ['echecks', 'E-Checks']]} active={tab} onChange={setTab} />
      {tab === 'tasks' && <TaskSection searchLabel="Aufgaben durchsuchen" />}
      {tab === 'plans' && <PlanSection />}
      {tab === 'echecks' && <ECheckSection />}
    </div>
  )
}
