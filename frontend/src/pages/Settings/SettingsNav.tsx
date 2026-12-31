import { NavLink, useLocation, useNavigate } from 'react-router-dom'
import { SETTINGS_NAV_GROUPS } from '../../config/settingsNavigation'
import { usePermissions } from '../../services/roles'
import { leaveTo } from '../../hooks/useLeaveGuard'
import { settingAllowed } from './settingsAccess'
import './Settings.scss'

function SettingsNav() {
  const permissions = usePermissions()
  const { pathname } = useLocation()
  const navigate = useNavigate()
  const groups = SETTINGS_NAV_GROUPS
    .map((group) => ({ ...group, items: group.items.filter((item) => settingAllowed(item.href, permissions)) }))
    .filter((group) => group.items.length > 0)
  return (
    <div className="settings-sidebar">
      <h2 className="settings-sidebar__title">Einstellungen</h2>
      <div className="settings-sidebar__select">
        <select className="form-select" aria-label="Einstellungsbereich" value={pathname} onChange={event => leaveTo(event.target.value, navigate)}>
          {groups.map(group => <optgroup key={group.label} label={group.label}>{group.items.map(item => <option key={item.href} value={item.href}>{item.label}</option>)}</optgroup>)}
        </select>
      </div>
      {groups.map((group) => (
        <div key={group.label} className="settings-sidebar__group">
          <div className="settings-sidebar__group-label">{group.label}</div>
          {group.items.map((item) => {
            const IconComponent = item.icon
            return (
              <NavLink
                key={item.href}
                to={item.href}
                className={({ isActive }) =>
                  `settings-sidebar__link${isActive ? ' settings-sidebar__link--active' : ''}`
                }
              >
                <IconComponent size={16} />
                {item.label}
              </NavLink>
            )
          })}
        </div>
      ))}
    </div>
  )
}

export default SettingsNav
