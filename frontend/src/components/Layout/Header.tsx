import { useLocation, useNavigate } from 'react-router-dom'
import { useState, useRef, useEffect } from 'react'
import { NotificationCenter } from '../NotificationCenter/NotificationCenter'
import { ChevronRight, Search, Plus, FolderKanban, Receipt, Users, ScanLine, type LucideIcon } from 'lucide-react'
import { usePermissions, type Permissions } from '../../services/roles'
import { breadcrumbsFor } from '../../config/breadcrumbs'
import './Header.scss'

interface NewMenuAction {
  label: string
  icon: LucideIcon
  href: string
  allowed: (permissions: Permissions) => boolean
}

const newMenuActions: NewMenuAction[] = [
  { label: 'Neues Projekt', icon: FolderKanban, href: '/projects/new', allowed: (p) => p.manage },
  { label: 'Neue Rechnung', icon: Receipt, href: '/invoices/new', allowed: (p) => p.manage },
  { label: 'Neuer Kontakt', icon: Users, href: '/contacts?new=true', allowed: (p) => p.write },
  { label: 'Equipment scannen', icon: ScanLine, href: '/scanner', allowed: (p) => p.write },
]

function Header() {
  const location = useLocation()
  const navigate = useNavigate()
  const [newMenuOpen, setNewMenuOpen] = useState(false)
  const permissions = usePermissions()
  const actions = newMenuActions.filter((action) => action.allowed(permissions))
  const newMenuRef = useRef<HTMLDivElement>(null)

  const breadcrumbs = breadcrumbsFor(location.pathname)

  // Close new menu on outside click
  useEffect(() => {
    function handleClickOutside(e: MouseEvent) {
      if (newMenuRef.current && !newMenuRef.current.contains(e.target as Node)) {
        setNewMenuOpen(false)
      }
    }
    if (newMenuOpen) {
      document.addEventListener('mousedown', handleClickOutside)
      return () => document.removeEventListener('mousedown', handleClickOutside)
    }
  }, [newMenuOpen])

  // Open Command Palette on click
  const handleSearchClick = () => {
    // Dispatch keyboard event to trigger the existing CommandPalette
    const isMac = navigator.platform.includes('Mac')
    const event = new KeyboardEvent('keydown', {
      key: 'k',
      code: 'KeyK',
      metaKey: isMac,
      ctrlKey: !isMac,
      bubbles: true,
    })
    document.dispatchEvent(event)
  }

  return (
    <>
      <header className="topbar">
        <div className="topbar__left">
          <nav className="topbar__breadcrumb" aria-label="Brotkrumenpfad">
            {breadcrumbs.map((crumb, index) => (
              <span key={`${index}-${crumb.label}`} className="topbar__breadcrumb-item">
                {index > 0 && <ChevronRight size={12} className="topbar__breadcrumb-sep" />}
                {index === breadcrumbs.length - 1 ? (
                  <span className="topbar__breadcrumb-current" aria-current="page">{crumb.label}</span>
                ) : crumb.href === undefined ? (
                  <span>{crumb.label}</span>
                ) : (
                  <button
                    className="topbar__breadcrumb-link"
                    onClick={() => navigate(crumb.href!)}
                  >
                    {crumb.label}
                  </button>
                )}
              </span>
            ))}
          </nav>
        </div>

        <div className="topbar__right">
          {/* Search pill */}
          <button className="topbar__search-pill" aria-label="Suchen" onClick={handleSearchClick}>
            <Search size={14} />
            <span className="topbar__search-text">Suchen...</span>
            <kbd className="topbar__search-kbd">{navigator.platform.includes('Mac') ? '\u2318' : 'Ctrl+'}K</kbd>
          </button>

          {/* Notifications */}
          <NotificationCenter />

          {/* "+ Neu" dropdown */}
          {actions.length > 0 && <div className="topbar__new-wrapper" ref={newMenuRef}>
            <button
              className="topbar__new-btn"
              aria-label="Neu anlegen"
              aria-expanded={newMenuOpen}
              onClick={() => setNewMenuOpen(!newMenuOpen)}
            >
              <Plus size={16} />
              <span>Neu</span>
            </button>
            {newMenuOpen && (
              <div className="topbar__new-menu">
                {actions.map((action) => {
                  const IconComp = action.icon
                  return (
                    <button
                      key={action.href}
                      className="topbar__new-menu-item"
                      onClick={() => {
                        setNewMenuOpen(false)
                        navigate(action.href)
                      }}
                    >
                      <IconComp size={16} />
                      <span>{action.label}</span>
                    </button>
                  )
                })}
              </div>
            )}
          </div>}
        </div>
      </header>
    </>
  )
}

export default Header
