import { Outlet, useLocation } from 'react-router-dom'
import { usePermissions } from '../../services/roles'
import SettingsNav from './SettingsNav'
import { settingAllowed } from './settingsAccess'
import './Settings.scss'

function SettingsLayout() {
  const { pathname } = useLocation()
  const allowed = settingAllowed(pathname, usePermissions())
  return (
    <div className="settings-layout">
      <SettingsNav />
      <div className="settings-outlet">
        {allowed ? <Outlet /> : <div className="sp-page"><div className="sp-header"><h1>Kein Zugriff</h1><p>Diese Einstellung können nur Administratoren öffnen.</p></div></div>}
      </div>
    </div>
  )
}

export default SettingsLayout
