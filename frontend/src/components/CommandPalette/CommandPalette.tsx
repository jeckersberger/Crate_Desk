import { useEffect, useLayoutEffect, useState, useRef, useCallback, useMemo } from 'react'
import { useNavigate } from 'react-router-dom'
import { useQueries } from '@tanstack/react-query'
import { NAV_LINKS, type ModuleId } from '../../config/modules'
import { quickSearch, type QuickArea } from '../../services/quickSearch'
import { usePermissions } from '../../services/roles'
import { useAuthStore } from '../../stores/authStore'
import { useModuleVisible } from '../../stores/moduleStore'
import { ItemIcon } from './ItemIcon'
import styles from './CommandPalette.module.scss'

// ---------------------------------------------------------------------------
// Types
// ---------------------------------------------------------------------------

interface CommandItem {
  id: string
  title: string
  subtitle?: string
  category: Category
  path: string
  shortcut?: string
}

type Category =
  | 'recent'
  | 'navigation'
  | 'equipment'
  | 'projekte'
  | 'kontakte'
  | 'rechnungen'
  | 'aktionen'

const CATEGORY_LABELS: Record<Category, string> = {
  recent: 'Zuletzt besucht',
  navigation: 'Navigation',
  equipment: 'Equipment',
  projekte: 'Projekte',
  kontakte: 'Kontakte',
  rechnungen: 'Rechnungen',
  aktionen: 'Aktionen',
}

const CATEGORY_ORDER: Category[] = [
  'recent',
  'navigation',
  'equipment',
  'projekte',
  'kontakte',
  'rechnungen',
  'aktionen',
]

// ---------------------------------------------------------------------------
// Static data
// ---------------------------------------------------------------------------

const NAVIGATION_ITEMS: CommandItem[] = [
  { id: 'nav-dashboard', title: 'Übersicht', subtitle: 'Startseite', category: 'navigation', path: '/', shortcut: 'G D' },
  { id: 'nav-equipment', title: 'Equipment', subtitle: 'Alle Geräte', category: 'navigation', path: '/equipment', shortcut: 'G E' },
  { id: 'nav-projects', title: 'Projekte', subtitle: 'Alle Projekte', category: 'navigation', path: '/projects', shortcut: 'G P' },
  { id: 'nav-invoices', title: 'Rechnungen', subtitle: 'Alle Rechnungen', category: 'navigation', path: '/invoices', shortcut: 'G I' },
  { id: 'nav-contacts', title: 'Kontakte', subtitle: 'CRM', category: 'navigation', path: '/contacts', shortcut: 'G C' },
  { id: 'nav-calendar', title: 'Kalender', subtitle: 'Terminübersicht', category: 'navigation', path: '/calendar' },
  { id: 'nav-quotes', title: 'Angebote', subtitle: 'Kostenvoranschläge', category: 'navigation', path: '/quotes' },
  { id: 'nav-scanner', title: 'Scanner', subtitle: 'Barcode / QR', category: 'navigation', path: '/scanner', shortcut: 'G S' },
  { id: 'nav-reports', title: 'Auswertungen', subtitle: 'Kennzahlen & Analysen', category: 'navigation', path: '/reports' },
  { id: 'nav-maintenance', title: 'Wartung & Prüfungen', subtitle: 'DGUV, Inspektionen', category: 'navigation', path: '/maintenance' },
  { id: 'nav-transport', title: 'Transport & Fuhrpark', subtitle: 'Touren & Fahrzeuge', category: 'navigation', path: '/transport' },
  { id: 'nav-warehouse', title: 'Lager & Standorte', subtitle: 'Lagerverwaltung', category: 'navigation', path: '/warehouse', shortcut: 'G W' },
  { id: 'nav-insurance', title: 'Versicherungen', subtitle: 'Policen & Schäden', category: 'navigation', path: '/insurance' },
  { id: 'nav-documents', title: 'Dokumente', subtitle: 'Dateiverwaltung', category: 'navigation', path: '/documents' },
  { id: 'nav-mail', title: 'E-Mail / Postfach', subtitle: 'Posteingang', category: 'navigation', path: '/mail/inbox' },
  { id: 'nav-ai', title: 'KI-Assistent', subtitle: 'KI-Hilfe', category: 'navigation', path: '/ai' },
  { id: 'nav-guide', title: 'Einrichtung und Hilfe', subtitle: 'Nächste Schritte und Anleitungen', category: 'navigation', path: '/setup-guide' },
  { id: 'nav-audit', title: 'Protokoll', subtitle: 'Änderungsprotokoll', category: 'navigation', path: '/audit' },
  { id: 'nav-timetracking', title: 'Zeiterfassung', subtitle: 'Stunden erfassen', category: 'navigation', path: '/time-tracking' },
  { id: 'nav-workshop', title: 'Werkstatt', subtitle: 'Reparaturen', category: 'navigation', path: '/workshop' },
  { id: 'nav-crew', title: 'Crew', subtitle: 'Mitarbeiter', category: 'navigation', path: '/crew' },
  { id: 'nav-federation', title: 'Partner & Zumietung', subtitle: 'Partnerfirmen und zugemietetes Material', category: 'navigation', path: '/federation' },
  { id: 'nav-bundles', title: 'Equipment-Sets', subtitle: 'Geräte, die zusammengehören', category: 'navigation', path: '/equipment/bundles' },
  { id: 'nav-prices', title: 'Mietpreise', subtitle: 'Mietfaktoren und Preisregeln', category: 'navigation', path: '/equipment/prices' },
  { id: 'nav-types', title: 'Equipment-Typen', subtitle: 'Vorlagen für gleiche Geräte', category: 'navigation', path: '/equipment/types' },
  { id: 'nav-shortages', title: 'Engpässe', subtitle: 'Fehlende Geräte im Zeitraum', category: 'navigation', path: '/shortages' },
  { id: 'nav-labels', title: 'Etiketten drucken', subtitle: 'Barcodes und QR-Codes', category: 'navigation', path: '/equipment/labels' },
  { id: 'nav-tasks', title: 'Aufgaben', subtitle: 'Wer macht was bis wann', category: 'navigation', path: '/tasks' },
  { id: 'nav-disposition', title: 'Disposition', subtitle: 'Ressourcenplanung', category: 'navigation', path: '/disposition' },
  { id: 'nav-settings', title: 'Einstellungen', subtitle: 'Konfiguration', category: 'navigation', path: '/settings' },
]

const ACTION_ITEMS: CommandItem[] = [
  { id: 'act-new-project', title: 'Neues Projekt erstellen', subtitle: 'Projekt anlegen', category: 'aktionen', path: '/projects/new', shortcut: 'Ctrl+N' },
  { id: 'act-scanner', title: 'Equipment scannen', subtitle: 'Barcode / QR scannen', category: 'aktionen', path: '/scanner' },
  { id: 'act-new-invoice', title: 'Neue Rechnung', subtitle: 'Rechnung erstellen', category: 'aktionen', path: '/invoices/new' },
  { id: 'act-new-contact', title: 'Neuer Kontakt', subtitle: 'Kontakt anlegen', category: 'aktionen', path: '/contacts?new=true' },
  { id: 'act-new-equipment', title: 'Neues Gerät', subtitle: 'Gerät anlegen', category: 'aktionen', path: '/equipment/new' },
  { id: 'act-new-quote', title: 'Neues Angebot', subtitle: 'Angebot erstellen', category: 'aktionen', path: '/quotes/new' },
  { id: 'act-new-crew', title: 'Neues Crew-Mitglied', subtitle: 'Mitarbeiter anlegen', category: 'aktionen', path: '/crew/new' },
  { id: 'act-new-document', title: 'Neues Dokument', subtitle: 'Dokument hochladen', category: 'aktionen', path: '/documents/new' },
]

// ---------------------------------------------------------------------------
// Recent items (localStorage)
// ---------------------------------------------------------------------------

const recentKey = () => {
  const { tenantId, user } = useAuthStore.getState()
  return `cratedesk_recent_${tenantId}_${user?.id}`
}
const MAX_RECENT = 5

function getRecentItems(): CommandItem[] {
  try {
    const raw = localStorage.getItem(recentKey())
    if (!raw) return []
    return JSON.parse(raw) as CommandItem[]
  } catch {
    return []
  }
}

function addRecentItem(item: CommandItem) {
  const recents = getRecentItems().filter((r) => r.path !== item.path)
  recents.unshift({ ...item, id: `recent-${item.id}`, category: 'recent' })
  if (recents.length > MAX_RECENT) recents.length = MAX_RECENT
  localStorage.setItem(recentKey(), JSON.stringify(recents))
}

// ---------------------------------------------------------------------------
// Fuzzy / substring match
// ---------------------------------------------------------------------------

function matchesSearch(query: string, ...fields: (string | undefined)[]): boolean {
  const q = query.toLowerCase()
  return fields.some((f) => f && f.toLowerCase().includes(q))
}

// ---------------------------------------------------------------------------
// Areas searched on the server
// ---------------------------------------------------------------------------

const SEARCH_AREAS: { area: QuickArea; module?: ModuleId }[] = [
  { area: 'equipment', module: 'warehouse' },
  { area: 'projekte', module: 'projects' },
  { area: 'kontakte' },
  { area: 'rechnungen', module: 'finance' },
]

/** Seiten zum Anlegen, die nur mit Schreibrecht nutzbar sind. */
const ACTION_NEEDS: Record<string, 'manage' | 'write'> = {
  'act-new-project': 'manage', 'act-new-invoice': 'manage', 'act-new-quote': 'manage', 'act-new-equipment': 'manage', 'act-new-crew': 'manage',
  'act-new-contact': 'write', 'act-new-document': 'write',
}

// ---------------------------------------------------------------------------
// Component
// ---------------------------------------------------------------------------

export function CommandPalette() {
  const [isOpen, setIsOpen] = useState(false)
  const [search, setSearch] = useState('')
  const [debouncedSearch, setDebouncedSearch] = useState('')
  const [selectedIndex, setSelectedIndex] = useState(0)
  const permissions = usePermissions()
  const moduleVisible = useModuleVisible()
  const isAuthenticated = useAuthStore(state => state.isAuthenticated)
  const navigate = useNavigate()
  const inputRef = useRef<HTMLInputElement>(null)
  const listRef = useRef<HTMLDivElement>(null)

  // Debounce search input
  useEffect(() => {
    const timer = setTimeout(() => setDebouncedSearch(search), 120)
    return () => clearTimeout(timer)
  }, [search])

  const term = debouncedSearch.trim()
  const areas = SEARCH_AREAS.filter(({ area, module }) => moduleVisible(module) && (area !== 'rechnungen' || permissions.manage))
  const { hits, loading, failed } = useQueries({
    queries: areas.map(({ area }) => ({ queryKey: ['quick-search', area, term], queryFn: () => quickSearch[area](term), enabled: isOpen && isAuthenticated && term.length >= 2, staleTime: 30_000 })),
    combine: results => ({
      hits: results.flatMap((result, index) => (result.data ?? []).map((hit): CommandItem => ({
        ...hit, id: `${areas[index].area}-${hit.id}`, category: areas[index].area,
      }))),
      loading: results.some(result => result.isLoading),
      failed: results.flatMap((result, index) => result.isError ? [CATEGORY_LABELS[areas[index].area]] : []),
    }),
  })

  // Build flat results list grouped by category
  const { flatResults, groupedResults } = useMemo(() => {
    const q = debouncedSearch.trim()
    const recents = getRecentItems()

    const allItems: CommandItem[] = [
      ...recents,
      ...NAVIGATION_ITEMS.filter(item => {
        const area = NAV_LINKS.find(link => link.href === item.path)
        return moduleVisible(area?.module) && (!area?.visible || area.visible(permissions))
      }),
      ...ACTION_ITEMS.filter(item => !ACTION_NEEDS[item.id] || permissions[ACTION_NEEDS[item.id]]),
    ]

    const filtered = q
      ? [...allItems.filter((item) => matchesSearch(q, item.title, item.subtitle, CATEGORY_LABELS[item.category])), ...hits]
      : allItems

    // Group by category in defined order
    const grouped: { category: Category; label: string; items: CommandItem[] }[] = []
    const flat: CommandItem[] = []

    for (const cat of CATEGORY_ORDER) {
      const items = filtered.filter((i) => i.category === cat)
      if (items.length === 0) continue
      // When searching, skip recent (already mixed in with other categories)
      if (q && cat === 'recent') continue
      // Without search, limit recent to what we have and navigation to 6
      const limited = !q && cat === 'navigation' ? items.slice(0, 8) : items
      grouped.push({ category: cat, label: CATEGORY_LABELS[cat], items: limited })
      flat.push(...limited)
    }

    return { flatResults: flat, groupedResults: grouped }
  }, [debouncedSearch, hits, moduleVisible, permissions])

  // Reset selected index on search change
  useEffect(() => {
    setSelectedIndex(0)
  }, [debouncedSearch])

  // Scroll selected item into view
  useEffect(() => {
    const listEl = listRef.current
    if (!listEl) return
    const selected = listEl.querySelector(`[data-index="${selectedIndex}"]`) as HTMLElement
    if (selected) {
      selected.scrollIntoView({ block: 'nearest' })
    }
  }, [selectedIndex])

  const close = useCallback(() => {
    setIsOpen(false)
    setSearch('')
    setDebouncedSearch('')
    setSelectedIndex(0)
  }, [])

  const handleSelect = useCallback(
    (item: CommandItem) => {
      // Track recent item (use original item, not the recent-prefixed version)
      const original = item.category === 'recent'
        ? { ...item, id: item.id.replace('recent-', ''), category: 'navigation' as Category }
        : item
      addRecentItem(original)
      navigate(item.path)
      close()
    },
    [navigate, close]
  )

  // Global keyboard handler
  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      // Ctrl+K / Cmd+K to toggle
      if ((e.metaKey || e.ctrlKey) && e.key === 'k') {
        e.preventDefault()
        if (isOpen) {
          close()
        } else {
          setIsOpen(true)
        }
        return
      }

      if (!isOpen) return

      switch (e.key) {
        case 'ArrowUp':
          e.preventDefault()
          setSelectedIndex((prev) =>
            prev > 0 ? prev - 1 : flatResults.length - 1
          )
          break
        case 'ArrowDown':
          e.preventDefault()
          setSelectedIndex((prev) =>
            prev < flatResults.length - 1 ? prev + 1 : 0
          )
          break
        case 'Enter':
          e.preventDefault()
          if (flatResults[selectedIndex]) {
            handleSelect(flatResults[selectedIndex])
          }
          break
        case 'Escape':
          e.preventDefault()
          close()
          break
      }
    }

    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [isOpen, selectedIndex, flatResults, handleSelect, close])

  // Focus right away, otherwise the first letters typed after opening are lost
  useLayoutEffect(() => { if (isOpen) inputRef.current?.focus() }, [isOpen])

  if (!isOpen || !isAuthenticated) return null

  let globalIndex = -1

  return (
    <div className={styles.backdrop} onClick={close}>
      <div className={styles.palette} onClick={(e) => e.stopPropagation()}>
        {/* Search bar */}
        <div className={styles.searchBar}>
          <svg className={styles.searchBar__icon} width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
            <circle cx="11" cy="11" r="8" />
            <line x1="21" y1="21" x2="16.65" y2="16.65" />
          </svg>
          <input
            ref={inputRef}
            type="text"
            className={styles.searchBar__input}
            placeholder="Suchen oder Aktion ausführen..."
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            autoComplete="off"
            spellCheck={false}
          />
          <kbd className={styles.searchBar__kbd}>ESC</kbd>
        </div>

        {/* Results */}
        <div className={styles.results} ref={listRef}>
          {loading && (
            <div className={styles.loading}>
              <span className={styles.loading__spinner} />
              Suche läuft…
            </div>
          )}
          {failed.length > 0 && <div className={styles.empty} role="alert"><span>{failed.join(', ')}: Suche nicht möglich</span></div>}

          {!loading && flatResults.length === 0 && (
            <div className={styles.empty}>
              <span className={styles.empty__icon}>🔍</span>
              <span>Keine Ergebnisse für &ldquo;{debouncedSearch}&rdquo;</span>
            </div>
          )}

          {
            groupedResults.map((group) => (
              <div key={group.category} className={styles.group}>
                <div className={styles.group__header}>{group.label}</div>
                {group.items.map((item) => {
                  globalIndex++
                  const idx = globalIndex
                  return (
                    <button
                      key={item.id}
                      data-index={idx}
                      className={`${styles.item} ${idx === selectedIndex ? styles['item--active'] : ''}`}
                      onClick={() => handleSelect(item)}
                      onMouseEnter={() => setSelectedIndex(idx)}
                    >
                      <span className={styles.item__icon}><ItemIcon item={item} /></span>
                      <div className={styles.item__content}>
                        <span className={styles.item__title}>{item.title}</span>
                        {item.subtitle && (
                          <span className={styles.item__subtitle}>{item.subtitle}</span>
                        )}
                      </div>
                      {item.shortcut && (
                        <kbd className={styles.item__shortcut}>{item.shortcut}</kbd>
                      )}
                      <svg className={styles.item__arrow} width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                        <polyline points="9 18 15 12 9 6" />
                      </svg>
                    </button>
                  )
                })}
              </div>
            ))}
        </div>

        {/* Footer */}
        <div className={styles.footer}>
          <div className={styles.footer__hints}>
            <span className={styles.footer__hint}>
              <kbd className={styles.footer__key}>↑</kbd>
              <kbd className={styles.footer__key}>↓</kbd>
              <span>Navigieren</span>
            </span>
            <span className={styles.footer__hint}>
              <kbd className={styles.footer__key}>↵</kbd>
              <span>Öffnen</span>
            </span>
            <span className={styles.footer__hint}>
              <kbd className={styles.footer__key}>ESC</kbd>
              <span>Schließen</span>
            </span>
          </div>
          <span className={styles.footer__count}>
            {flatResults.length} Ergebnis{flatResults.length !== 1 ? 'se' : ''}
          </span>
        </div>
      </div>
    </div>
  )
}
