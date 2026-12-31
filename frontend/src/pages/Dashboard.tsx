import { useState } from 'react'
import { Check, SlidersHorizontal } from 'lucide-react'
import { WidgetGrid } from '../components/DashboardWidgets'
import { dateWords } from '../i18n/runtime'
import { PartnerReturnNotice } from './Federation/loans/PartnerReturns'
import { SetupNotice } from './Guide/SetupNotice'
import { BackupNotice } from './Settings/BackupNotice'
import './Dashboard.scss'

function DashboardPage() {
  const [editing, setEditing] = useState(false)
  const today = new Intl.DateTimeFormat(dateWords(), { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' }).format(new Date())
  return (
    <div className="dashboard">
      <div className="dashboard__header">
        <div>
          <h1 className="dashboard__title">Übersicht</h1>
          <p className="dashboard__subtitle">{today}</p>
        </div>
        <button type="button" className={`btn ${editing ? 'btn--primary' : 'btn--secondary'}`} onClick={() => setEditing(!editing)}>
          {editing ? <><Check size={16} aria-hidden="true" /> Fertig</> : <><SlidersHorizontal size={16} aria-hidden="true" /> Anpassen</>}
        </button>
      </div>

      <BackupNotice />
      <SetupNotice />
      <PartnerReturnNotice />
      <WidgetGrid editing={editing} />
    </div>
  )
}

export default DashboardPage
