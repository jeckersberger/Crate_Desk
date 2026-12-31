import { useState, useRef, useMemo, useCallback, useEffect } from 'react'
import { useNavigate } from 'react-router-dom'
import { Package } from 'lucide-react'
import { rentalError } from '../../services/projectRental'
import {
  addDays, barPlace, buildAllocations, DAY_NAMES_DE, getMonday, isSameDay, isWeekend, MONTH_NAMES_DE, MONTH_SHORT_DE, startOfDay,
  type Allocation,
} from '../Disposition/disposition-utils'
import { PlanningPager } from '../Disposition/PlanningPager'
import { usePlanningRows } from '../Disposition/usePlanningRows'
import './EquipmentTimeline.scss'

// ============================================================================
// Types
// ============================================================================

type ViewMode = 'day' | 'week'

interface TooltipData {
  booking: Allocation
  x: number
  y: number
}

// ============================================================================
// Component
// ============================================================================

function EquipmentTimeline() {
  const navigate = useNavigate()
  const gridBodyRef = useRef<HTMLDivElement>(null)
  const sidebarBodyRef = useRef<HTMLDivElement>(null)
  const gridHeaderRef = useRef<HTMLDivElement>(null)

  const [viewMode, setViewMode] = useState<ViewMode>('day')
  const [startDate, setStartDate] = useState(() => getMonday(new Date()))
  const [tooltip, setTooltip] = useState<TooltipData | null>(null)

  const today = useMemo(() => startOfDay(new Date()), [])

  // Number of visible days depends on view mode
  const visibleDays = viewMode === 'day' ? 28 : 56 // 4 weeks or 8 weeks
  const cellWidth = viewMode === 'day' ? 48 : 22

  // Generate array of visible dates
  const dates = useMemo(() => {
    const result: Date[] = []
    for (let i = 0; i < visibleDays; i++) {
      result.push(addDays(startDate, i))
    }
    return result
  }, [startDate, visibleDays])

  const endDate = dates[dates.length - 1]

  const { term, setTerm, searching, page, setPage, total, rows, availability, projects, isLoading, error, retry } = usePlanningRows(startDate, endDate)
  const bookings = useMemo(() => buildAllocations(availability, projects), [availability, projects])

  // Index bookings by equipment ID for fast lookup
  const bookingsByEquipment = useMemo(() => {
    const map = new Map<string, Allocation[]>()
    bookings.forEach(b => {
      if (!map.has(b.equipmentId)) map.set(b.equipmentId, [])
      map.get(b.equipmentId)!.push(b)
    })
    return map
  }, [bookings])

  // ---- Sync sidebar + grid scroll ----

  const handleGridScroll = useCallback(() => {
    const gridBody = gridBodyRef.current
    const sidebarBody = sidebarBodyRef.current
    const gridHeader = gridHeaderRef.current

    if (gridBody && sidebarBody) {
      sidebarBody.scrollTop = gridBody.scrollTop
    }
    if (gridBody && gridHeader) {
      gridHeader.scrollLeft = gridBody.scrollLeft
    }
  }, [])

  useEffect(() => {
    const gridBody = gridBodyRef.current
    if (gridBody) {
      gridBody.addEventListener('scroll', handleGridScroll, { passive: true })
      return () => gridBody.removeEventListener('scroll', handleGridScroll)
    }
  }, [handleGridScroll])

  // Scroll today into view on first load
  useEffect(() => {
    if (!isLoading && gridBodyRef.current) {
      const todayIdx = dates.findIndex(d => isSameDay(d, today))
      if (todayIdx > 3) {
        const scrollTo = (todayIdx - 3) * cellWidth
        gridBodyRef.current.scrollLeft = scrollTo
        if (gridHeaderRef.current) gridHeaderRef.current.scrollLeft = scrollTo
      }
    }
  }, [isLoading, dates, today, cellWidth])

  // ---- Navigation ----

  const goToday = () => {
    setStartDate(getMonday(new Date()))
  }

  const goPrev = () => {
    setStartDate(prev => addDays(prev, viewMode === 'day' ? -7 : -14))
  }

  const goNext = () => {
    setStartDate(prev => addDays(prev, viewMode === 'day' ? 7 : 14))
  }

  // ---- Bar position calculation ----

  const getBarStyle = useCallback((booking: Allocation): React.CSSProperties | null => {
    return barPlace(booking, startDate, visibleDays, cellWidth)
  }, [startDate, visibleDays, cellWidth])

  // ---- Tooltip handlers ----

  const handleBarHover = useCallback((e: React.MouseEvent, booking: Allocation) => {
    setTooltip({
      booking,
      x: e.clientX + 12,
      y: e.clientY - 10,
    })
  }, [])

  const handleBarMove = useCallback((e: React.MouseEvent) => {
    setTooltip(prev => prev ? { ...prev, x: e.clientX + 12, y: e.clientY - 10 } : null)
  }, [])

  const handleBarLeave = useCallback(() => {
    setTooltip(null)
  }, [])

  // ---- Status dot color ----

  const getStatusColor = (status: string): string => {
    switch (status) {
      case 'available': return '#10b981'
      case 'reserved': return '#3b82f6'
      case 'checked_out': return '#8b5cf6'
      case 'in_maintenance': return '#f59e0b'
      case 'damaged': return '#ef4444'
      case 'retired': return '#6b7280'
      default: return '#6b7280'
    }
  }

  // ---- Today line position ----

  const todayLineLeft = useMemo(() => {
    const todayMs = today.getTime()
    const startMs = startDate.getTime()
    const diff = (todayMs - startMs) / 86400000
    if (diff < 0 || diff >= visibleDays) return null
    return diff * cellWidth + cellWidth / 2
  }, [today, startDate, visibleDays, cellWidth])

  // ============================================================================
  // Render
  // ============================================================================

  return (
    <div className="timelinePage">
      {/* Header */}
      <div className="header">
        <div className="headerLeft">
          <h1 className="title">Verfügbarkeits-Zeitleiste</h1>
          <p className="subtitle">Equipment-Auslastung und Projektplanung im Überblick</p>
        </div>
        <div className="headerActions">
          <button
            className="btn btn--secondary"
            onClick={() => navigate('/equipment')}
          >
            Zurück zur Liste
          </button>
          <button
            className="btn btn--primary"
            onClick={() => navigate('/equipment/new')}
          >
            + Equipment hinzufügen
          </button>
        </div>
      </div>

      {/* Toolbar */}
      <div className="toolbar">
        <div className="dateNav">
          <button className="navBtn" onClick={goPrev} title="Zurück">
            &#9664;
          </button>
          <button className="navBtn navBtnActive" onClick={goToday}>
            Heute
          </button>
          <button className="navBtn" onClick={goNext} title="Vorwärts">
            &#9654;
          </button>
          <span className="dateDisplay">
            {MONTH_NAMES_DE[startDate.getMonth()]} {startDate.getFullYear()}
            {startDate.getMonth() !== endDate.getMonth() && ` – ${MONTH_SHORT_DE[endDate.getMonth()]} ${endDate.getFullYear()}`}
          </span>
        </div>

        <input type="search" placeholder="Name, SKU oder Barcode suchen..." aria-label="Equipment suchen" value={term} onChange={event => setTerm(event.target.value)} />

        <div className="legend">
          <div className="legendItem">
            <span className="legendDot legendReserved" />
            <span>Reserviert</span>
          </div>
          <div className="legendItem">
            <span className="legendDot legendCheckedOut" />
            <span>Ausgegeben</span>
          </div>
          <div className="legendItem">
            <span className="legendDot legendAvailable" />
            <span>Verfügbar</span>
          </div>
        </div>

        <div className="zoomToggle">
          <button
            className={`zoomBtn ${viewMode === 'day' ? 'zoomBtnActive' : ''}`}
            onClick={() => setViewMode('day')}
          >
            Tage
          </button>
          <button
            className={`zoomBtn ${viewMode === 'week' ? 'zoomBtnActive' : ''}`}
            onClick={() => setViewMode('week')}
          >
            Wochen
          </button>
        </div>
      </div>

      {/* Timeline */}
      {error ? (
        <div className="emptyState" role="alert">
          <div className="emptyStateText">Die verbindlichen Belegungen konnten nicht geladen werden.</div>
          <p>{rentalError(error)} Es wird kein unbestätigter Zeitplan angezeigt.</p>
          <button className="btn btn--primary" onClick={retry}>Erneut laden</button>
        </div>
      ) : isLoading ? (
        <div className="loadingState">Lade Zeitleiste...</div>
      ) : rows.length === 0 && searching ? (
        <div className="emptyState"><div className="emptyStateText">Kein Equipment zur Suche gefunden</div></div>
      ) : rows.length === 0 ? (
        <div className="emptyState">
          <div className="emptyStateIcon"><Package size={40} strokeWidth={1.5} aria-hidden="true" /></div>
          <div className="emptyStateText">Noch kein Equipment vorhanden</div>
          <button className="btn btn--primary" onClick={() => navigate('/equipment/new')}>
            Erstes Equipment anlegen
          </button>
        </div>
      ) : (
        <div className="timelineContainer">
          {/* Left sidebar - equipment names */}
          <div className="sidebarColumn">
            <div className="sidebarHeader">Equipment</div>
            <div className="sidebarBody" ref={sidebarBodyRef}>
              {rows.map((row) => {
                if (row.type === 'category') {
                  return (
                    <div key={`cat-${row.catId}`} className="categoryGroupHeader">
                      <span className="categoryGroupHeaderDot" style={{ backgroundColor: row.color || '#6b7280' }} />
                      {row.name}
                    </div>
                  )
                }
                return (
                  <div
                    key={`eq-${row.eq.id}`}
                    className="equipmentRow"
                    onClick={() => navigate(`/equipment/${row.eq.id}`)}
                    title={row.eq.name}
                  >
                    <span
                      className="equipmentStatus"
                      style={{ backgroundColor: getStatusColor(row.eq.status) }}
                    />
                    <span className="equipmentName">{row.eq.name}</span>
                  </div>
                )
              })}
            </div>
          </div>

          {/* Right area - grid */}
          <div className="gridArea">
            {/* Grid header - dates */}
            <div className="gridHeader" ref={gridHeaderRef}>
              <div className="gridHeaderInner">
                {dates.map((date, idx) => {
                  const isToday = isSameDay(date, today)
                  const isWkend = isWeekend(date)
                  const showMonth = idx === 0 || date.getDate() === 1

                  return (
                    <div
                      key={idx}
                      className={`dayColumn ${isWkend ? 'dayColumnWeekend' : ''} ${isToday ? 'dayColumnToday' : ''}`}
                      style={{ width: cellWidth }}
                    >
                      <span className="dayName">{DAY_NAMES_DE[date.getDay()]}</span>
                      <span className="dayNumber">{date.getDate()}</span>
                      {showMonth && <span className="dayMonth">{MONTH_SHORT_DE[date.getMonth()]}</span>}
                    </div>
                  )
                })}
              </div>
            </div>

            {/* Grid body - rows with bars */}
            <div className="gridBody" ref={gridBodyRef}>
              <div className="gridBodyInner" style={{ width: visibleDays * cellWidth }}>
                {/* Today line */}
                {todayLineLeft !== null && (
                  <div className="todayLine" style={{ left: todayLineLeft }} />
                )}

                {rows.map((row) => {
                  if (row.type === 'category') {
                    return (
                      <div key={`catrow-${row.catId}`} className="categoryRowHeader">
                        {dates.map((date, dIdx) => (
                          <div
                            key={dIdx}
                            className={`gridCell ${isWeekend(date) ? 'gridCellWeekend' : ''}`}
                            style={{ width: cellWidth, height: 28 }}
                          />
                        ))}
                      </div>
                    )
                  }

                  const eqBookings = bookingsByEquipment.get(row.eq.id) || []

                  return (
                    <div key={`row-${row.eq.id}`} className="gridRow">
                      {/* Cell backgrounds */}
                      {dates.map((date, dIdx) => (
                        <div
                          key={dIdx}
                          className={`gridCell ${isWeekend(date) ? 'gridCellWeekend' : ''} ${isSameDay(date, today) ? 'gridCellToday' : ''}`}
                          style={{ width: cellWidth, height: 40 }}
                        />
                      ))}

                      {/* Booking bars */}
                      {eqBookings.map(booking => {
                        const barStyle = getBarStyle(booking)
                        if (!barStyle) return null

                        return (
                          <div
                            key={booking.id}
                            className={`bookingBar ${booking.checkedOut ? 'barCheckedOut' : 'barReserved'}`}
                            style={barStyle}
                            onClick={(e) => {
                              e.stopPropagation()
                              navigate(`/projects/${booking.projectId}`)
                            }}
                            onMouseEnter={(e) => handleBarHover(e, booking)}
                            onMouseMove={handleBarMove}
                            onMouseLeave={handleBarLeave}
                          >
                            <span className="bookingBarLabel">
                              {[booking.projectName, booking.times].filter(Boolean).join(' · ')}
                            </span>
                          </div>
                        )
                      })}
                    </div>
                  )
                })}
              </div>
            </div>
          </div>
        </div>
      )}

      {!error && <PlanningPager page={page} total={total} onPage={setPage} />}

      {/* Tooltip */}
      {tooltip && (
        <div
          className="tooltip"
          style={{ left: tooltip.x, top: tooltip.y }}
        >
          <div className={`tooltipType ${tooltip.booking.checkedOut ? 'tooltipTypeCheckedOut' : 'tooltipTypeReserved'}`}>
            {tooltip.booking.checkedOut ? 'Ausgegeben' : 'Reserviert'}
          </div>
          <p className="tooltipTitle">{tooltip.booking.projectName}</p>
          {tooltip.booking.clientName && (
            <div className="tooltipRow">
              <span className="tooltipRowLabel">Kunde</span>
              <span className="tooltipRowValue">{tooltip.booking.clientName}</span>
            </div>
          )}
          <div className="tooltipRow">
            <span className="tooltipRowLabel">Zeitraum</span>
            <span className="tooltipRowValue">
              {tooltip.booking.period}
              {tooltip.booking.overdue && ' · Rückgabe überfällig'}
            </span>
          </div>
        </div>
      )}
    </div>
  )
}

export default EquipmentTimeline
