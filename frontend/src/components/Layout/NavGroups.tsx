import { useState } from 'react'
import { ChevronDown, LifeBuoy, Settings, type LucideIcon } from 'lucide-react'
import { Link, useLocation } from 'react-router-dom'
import { NAV_GROUPS, type NavGroup, type NavLink } from '../../config/modules'
import { useBadgeCounts } from '../../hooks/useBadgeCounts'
import { usePermissions } from '../../services/roles'
import { useModuleVisible } from '../../stores/moduleStore'

const STORE = 'cratedesk_nav_groups'

const isActive = (pathname: string, href: string) => href === '/' ? pathname === '/' || pathname === '/dashboard' : pathname === href || pathname.startsWith(`${href}/`)

function savedGroups(): Record<string, boolean> {
  try {
    const value: unknown = JSON.parse(localStorage.getItem(STORE) ?? '{}')
    return value && typeof value === 'object' ? value as Record<string, boolean> : {}
  } catch { return {} }
}

function Item({ href, label, icon: Icon, active, count = 0, slim, onNavigate }: { href: string; label: string; icon: LucideIcon; active: boolean; count?: number; slim: boolean; onNavigate?: () => void }) {
  return (
    <Link to={href} className={`sidebar__nav-item ${active ? 'sidebar__nav-item--active' : ''}`} aria-current={active ? 'page' : undefined} title={slim ? label : undefined} aria-label={slim ? label : undefined} onClick={onNavigate}>
      <span className="sidebar__nav-icon"><Icon size={18} aria-hidden="true" />{slim && count > 0 && <span className="sidebar__badge sidebar__badge--dot" />}</span>
      {!slim && <span className="sidebar__nav-label">{label}</span>}
      {!slim && count > 0 && <span className="sidebar__badge sidebar__badge--count">{count}</span>}
    </Link>
  )
}

/** Alle Bereiche, nach Arbeit geordnet. Schmal zeigt sie nur die Symbole der offenen Gruppen. */
export function NavGroups({ slim = false, onNavigate }: { slim?: boolean; onNavigate?: () => void }) {
  const { pathname } = useLocation(), permissions = usePermissions(), moduleVisible = useModuleVisible(), counts = useBadgeCounts()
  const [chosen, setChosen] = useState(savedGroups)
  const badges = { invoices: counts.invoicesOverdue, mail: counts.mailUnread, stock: counts.stockLow }
  const count = (link: NavLink) => link.badge ? badges[link.badge] : 0
  const active = (link: NavLink) => isActive(pathname, link.activePath ?? link.href)
  const toggle = (group: NavGroup, open: boolean) => {
    const next = { ...chosen, [group.id]: open }
    setChosen(next)
    try { localStorage.setItem(STORE, JSON.stringify(next)) } catch { /* Ohne Speicher gilt die Auswahl bis zum Neuladen. */ }
  }
  const groups = NAV_GROUPS.map(group => ({ ...group, links: group.links.filter(link => moduleVisible(link.module) && (!link.visible || link.visible(permissions))) })).filter(group => group.links.length)
  const item = (link: NavLink) => <Item key={link.href} href={link.href} label={link.label} icon={link.icon} active={active(link)} count={count(link)} slim={slim} onNavigate={onNavigate} />

  return (
    <>
      {groups.map(group => {
        const { label } = group
        if (!label) return <div key={group.id} className="sidebar__nav-section">{group.links.map(item)}</div>
        // Der offene Bereich bleibt immer sichtbar, auch in einer zugeklappten Gruppe.
        const open = chosen[group.id] ?? group.open, shown = open ? group.links : group.links.filter(active)
        const hidden = group.links.filter(link => !shown.includes(link)).reduce((sum, link) => sum + count(link), 0)
        return (
          <div key={group.id} className="sidebar__nav-section">
            {!slim && (
              <button type="button" className="sidebar__group" aria-expanded={open} onClick={() => toggle(group, !open)}>
                <span>{label}</span>
                {hidden > 0 && <span className="sidebar__badge sidebar__badge--count">{hidden}</span>}
                <ChevronDown size={14} aria-hidden="true" />
              </button>
            )}
            {shown.map(item)}
          </div>
        )
      })}
      <div className="sidebar__nav-section sidebar__nav-section--bottom">
        <Item href="/setup-guide" label="Einrichtung und Hilfe" icon={LifeBuoy} active={isActive(pathname, '/setup-guide')} slim={slim} onNavigate={onNavigate} />
        <Item href="/settings" label="Einstellungen" icon={Settings} active={isActive(pathname, '/settings')} slim={slim} onNavigate={onNavigate} />
      </div>
    </>
  )
}
