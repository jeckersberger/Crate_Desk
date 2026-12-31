import { Link, useLocation, useNavigate } from 'react-router-dom'
import { useAuthStore } from '../../stores/authStore'
import { useThemeStore } from '../../stores/themeStore'
import React, { useState, useCallback, useRef, useEffect } from 'react'
import { useQuery } from '@tanstack/react-query'
import { softwareUpdate, systemVersion, updateFound } from '../../services/system'
import { signOut } from '../../services/auth'
import { usePermissions } from '../../services/roles'
import { useModuleVisible } from '../../stores/moduleStore'
import type { ModuleId } from '../../config/modules'
import {
  LayoutDashboard,
  FolderKanban,
  Package,
  ScanLine,
  Receipt,
  ChevronLeft,
  ChevronRight,
  Sun,
  Moon,
  LogOut,
  Menu,
  X,
  User,
  type LucideIcon,
} from 'lucide-react'
import { NavGroups } from './NavGroups'
import { NavigationLogo } from '../CompanyLogo/CompanyLogo'
import './Sidebar.scss'

interface NavItem {
  label: string
  href: string
  icon: LucideIcon
  module?: ModuleId
  managers?: boolean
}

// Flat list for mobile bottom nav
const mobileNavItems: NavItem[] = [
  { label: 'Übersicht', href: '/', icon: LayoutDashboard },
  { label: 'Projekte', href: '/projects', icon: FolderKanban, module: 'projects' },
  { label: 'Equipment', href: '/equipment', icon: Package, module: 'warehouse' },
  { label: 'Scanner', href: '/scanner', icon: ScanLine, module: 'warehouse' },
  { label: 'Finanzen', href: '/invoices', icon: Receipt, module: 'finance', managers: true },
]

function isActiveRoute(pathname: string, href: string): boolean {
  if (href === '/') return pathname === '/'
  return pathname === href || pathname.startsWith(href + '/')
}

function Sidebar() {
  const location = useLocation()
  const navigate = useNavigate()
  const isDarkMode = useThemeStore((state) => state.isDarkMode)
  const toggleDarkMode = useThemeStore((state) => state.toggleDarkMode)
  const user = useAuthStore((state) => state.user)
  const [collapsed, setCollapsed] = useState(false)
  const permissions = usePermissions()
  const moduleVisible = useModuleVisible()
  const shown = (item: NavItem) => moduleVisible(item.module) && (permissions.manage || !item.managers)
  const { data: version } = useQuery({
    queryKey: ['system-version'],
    queryFn: systemVersion,
    staleTime: 30 * 60 * 1000,
    retry: false,
  })
  const { data: update } = useQuery({
    queryKey: softwareUpdate.queryKey,
    queryFn: softwareUpdate.status,
    enabled: permissions.admin,
    staleTime: 30 * 60 * 1000,
    refetchInterval: 60 * 60 * 1000,
    retry: false,
  })
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false)
  const [userMenuOpen, setUserMenuOpen] = useState(false)
  const userMenuRef = useRef<HTMLDivElement>(null)

  const closeMobileMenu = useCallback(() => setMobileMenuOpen(false), [])

  useEffect(() => {
    function handleClickOutside(e: MouseEvent) {
      if (userMenuRef.current && !userMenuRef.current.contains(e.target as Node)) {
        setUserMenuOpen(false)
      }
    }
    if (userMenuOpen) {
      document.addEventListener('mousedown', handleClickOutside)
      return () => document.removeEventListener('mousedown', handleClickOutside)
    }
  }, [userMenuOpen])

  const handleLogout = () => {
    signOut()
    navigate('/login')
  }

  const userInitials = user?.name
    ? user.name.split(' ').map(n => n[0]).join('').toUpperCase().slice(0, 2)
    : user?.email?.[0]?.toUpperCase() || '?'

  return (
    <>
      {/* Desktop sidebar */}
      <aside className={`sidebar ${collapsed ? 'sidebar--collapsed' : ''}`}>
        <div className="sidebar__header">
          <div className="sidebar__logo">
            <NavigationLogo compact={collapsed} />
          </div>
          <button
            className="sidebar__collapse-btn"
            onClick={() => setCollapsed(!collapsed)}
            title={collapsed ? 'Sidebar einblenden' : 'Sidebar ausblenden'}
          >
            {collapsed ? <ChevronRight size={14} /> : <ChevronLeft size={14} />}
          </button>
        </div>

        <nav className="sidebar__nav">
          <NavGroups slim={collapsed} />
        </nav>

        <div className="sidebar__footer">
          <div className="sidebar__footer-row">
          <div className="sidebar__user-section" ref={userMenuRef}>
            <button
              className="sidebar__user-pill"
              onClick={() => setUserMenuOpen(!userMenuOpen)}
              title={collapsed ? (user?.name || 'Profil') : undefined}
            >
              <div className="sidebar__user-avatar">{userInitials}</div>
              {!collapsed && (
                <div className="sidebar__user-info">
                  <span className="sidebar__user-name">{user?.name || 'Profil'}</span>
                  <span className="sidebar__user-role">{user?.email || ''}</span>
                </div>
              )}
            </button>
            {userMenuOpen && (
              <div className={`sidebar__user-menu ${collapsed ? 'sidebar__user-menu--collapsed' : ''}`}>
                <button
                  className="sidebar__user-menu-item"
                  onClick={() => { setUserMenuOpen(false); navigate('/profile') }}
                >
                  <User size={16} />
                  <span>Profil</span>
                </button>
                <div className="sidebar__user-menu-divider" />
                <button
                  className="sidebar__user-menu-item sidebar__user-menu-item--danger"
                  onClick={() => { setUserMenuOpen(false); handleLogout() }}
                >
                  <LogOut size={16} />
                  <span>Abmelden</span>
                </button>
              </div>
            )}
          </div>

          <button
            className="sidebar__theme-toggle"
            onClick={toggleDarkMode}
            title={isDarkMode ? 'Hellmodus' : 'Dunkelmodus'}
          >
            {isDarkMode ? <Sun size={16} /> : <Moon size={16} />}
          </button>
          </div>

          {!collapsed && permissions.admin && updateFound(update) && (
            <Link to="/settings/update" className="sidebar__update">Update verfügbar: {update?.latest}</Link>
          )}
          {!collapsed && version && <p className="sidebar__version">{version}</p>}
        </div>
      </aside>

      {/* Mobile sidebar overlay */}
      {mobileMenuOpen && (
        <div className="mobile-overlay" onClick={closeMobileMenu}>
          <aside className="mobile-overlay__sidebar" onClick={(e) => e.stopPropagation()}>
            <div className="mobile-overlay__header">
              <div className="sidebar__logo">
                <NavigationLogo compact={false} />
              </div>
              <button className="mobile-overlay__close" onClick={closeMobileMenu}>
                <X size={20} />
              </button>
            </div>

            <nav className="mobile-overlay__nav">
              <NavGroups onNavigate={closeMobileMenu} />
            </nav>

            <div className="mobile-overlay__footer">
              <button className="mobile-overlay__theme-btn" onClick={toggleDarkMode}>
                {isDarkMode ? <Sun size={18} /> : <Moon size={18} />}
                <span>{isDarkMode ? 'Hellmodus' : 'Dunkelmodus'}</span>
              </button>
              <div className="mobile-overlay__user">
                <div className="sidebar__user-avatar">{userInitials}</div>
                <div className="sidebar__user-info">
                  <span className="sidebar__user-name">{user?.name || 'Profil'}</span>
                  <span className="sidebar__user-role">{user?.email || ''}</span>
                </div>
              </div>
              <button
                className="mobile-overlay__logout"
                onClick={() => { closeMobileMenu(); handleLogout(); }}
              >
                <LogOut size={16} />
                <span>Abmelden</span>
              </button>
            </div>
          </aside>
        </div>
      )}

      {/* Mobile bottom nav */}
      <nav className="mobile-nav">
        {mobileNavItems.filter(shown).map((item) => {
          const IconComponent = item.icon
          return (
            <Link
              key={item.href}
              to={item.href}
              className={`mobile-nav__item ${isActiveRoute(location.pathname, item.href) ? 'mobile-nav__item--active' : ''}`}
            >
              <span className="mobile-nav__icon">
                <IconComponent size={20} />
              </span>
              <span className="mobile-nav__label">{item.label}</span>
            </Link>
          )
        })}
        <button type="button" className="mobile-nav__item" onClick={() => setMobileMenuOpen(true)}>
          <span className="mobile-nav__icon"><Menu size={20} /></span>
          <span className="mobile-nav__label">Mehr</span>
        </button>
      </nav>
    </>
  )
}

export default React.memo(Sidebar)
