import { useNavigate } from 'react-router-dom'
import { PageHead } from './maintenanceViews'
import { TaskForm } from './TaskForm'
import '../../styles/modulePage.scss'
import './Maintenance.scss'

export default function NewMaintenanceTaskPage() {
  const navigate = useNavigate()
  return (
    <div className="module-ui">
      <PageHead title="Aufgabe anlegen" back={{ to: '/maintenance', label: 'Wartung' }} hint="Für wiederkehrende Arbeiten bitte einen Wartungsplan anlegen." />
      <div className="module-card"><TaskForm onSaved={task => navigate(`/maintenance/tasks/${task.id}`)} onCancel={() => navigate('/maintenance')} /></div>
    </div>
  )
}
