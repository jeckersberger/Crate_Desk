import { useState, useRef, useMemo, useCallback, useEffect } from 'react'
import { useNavigate } from 'react-router-dom'
import { rentalError } from '../../services/projectRental'
import {
  ViewMode, Allocation, TooltipData,
  DAY_NAMES_DE, MONTH_NAMES_DE, MONTH_SHORT_DE,
  startOfDay, addDays, isSameDay, isWeekend, getMonday,
  barPlace, buildAllocations, detectConflicts,
} from './disposition-utils'
import { PlanningPager } from './PlanningPager'
import { planningPageSize, usePlanningRows } from './usePlanningRows'
import './Disposition.scss'

function DispositionPage() {
  const navigate = useNavigate()
  const gridBodyRef = useRef<HTMLDivElement>(null)
  const sidebarBodyRef = useRef<HTMLDivElement>(null)
  const gridHeaderRef = useRef<HTMLDivElement>(null)

  const [viewMode, setViewMode] = useState<ViewMode>('week')
  const [startDate, setStartDate] = useState(() => getMonday(new Date()))
  const [tooltip, setTooltip] = useState<TooltipData | null>(null)

  const today = useMemo(() => startOfDay(new Date()), [])
  const visibleDays = viewMode === 'week' ? 28 : 56
  const cellWidth = viewMode === 'week' ? 42 : 20

  const dates = useMemo(() => {
    const result: Date[] = []
    for (let i = 0; i < visibleDays; i++) result.push(addDays(startDate, i))
    return result
  }, [startDate, visibleDays])
  const endDate = dates[dates.length - 1]

  const { term, setTerm, searching, page, setPage, total, rows, availability, projects, isLoading, error, retry } = usePlanningRows(startDate, endDate)

  // ---- Allocations and conflicts ----

  const allocations = useMemo(() => {
    return buildAllocations(availability, projects)
  }, [availability, projects])

  const allocationsByEquipment = useMemo(() => {
    const map = new Map<string, Allocation[]>()
    allocations.forEach(a => {
      if (!map.has(a.equipmentId)) map.set(a.equipmentId, [])
      map.get(a.equipmentId)!.push(a)
    })
    return map
  }, [allocations])

  const conflicts = useMemo(() => detectConflicts(allocations, availability), [allocations, availability])

  const conflictAllocIds = useMemo(() => {
    const ids = new Set<string>()
    conflicts.forEach(c => c.allocations.forEach(a => ids.add(a.id)))
    return ids
  }, [conflicts])

  const stats = useMemo(() => {
    const allocatedIds = new Set(allocations.map(a => a.equipmentId))
    return {
      allocated: allocatedIds.size,
      available: availability.filter(item => item.available > 0).length,
      conflictCount: conflicts.size,
    }
  }, [allocations, conflicts, availability])

  const legend = useMemo(() => [...new Map(allocations.map(a => [a.projectId, a])).values()].slice(0, 12), [allocations])

  // ---- Sync scroll between sidebar + grid ----

  const handleGridScroll = useCallback(() => {
    const g = gridBodyRef.current, s = sidebarBodyRef.current, h = gridHeaderRef.current
    if (g && s) s.scrollTop = g.scrollTop
    if (g && h) h.scrollLeft = g.scrollLeft
  }, [])

  useEffect(() => {
    const g = gridBodyRef.current
    if (g) {
      g.addEventListener('scroll', handleGridScroll, { passive: true })
      return () => g.removeEventListener('scroll', handleGridScroll)
    }
  }, [handleGridScroll])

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
  const goToday = () => setStartDate(getMonday(new Date()))
  const goPrev = () => setStartDate(prev => addDays(prev, viewMode === 'week' ? -7 : -14))
  const goNext = () => setStartDate(prev => addDays(prev, viewMode === 'week' ? 7 : 14))

  // ---- Bar position calculation ----

  const getBarStyle = useCallback((alloc: Allocation): React.CSSProperties | null => {
    const place = barPlace(alloc, startDate, visibleDays, cellWidth)
    return place && { ...place, backgroundColor: alloc.color, borderColor: alloc.color }
  }, [startDate, visibleDays, cellWidth])

  // ---- Tooltip handlers ----

  const handleBarHover = useCallback((e: React.MouseEvent, alloc: Allocation) => {
    const c = conflicts.get(alloc.equipmentId)
    setTooltip({
      allocation: alloc,
      conflict: c?.allocations.filter(a => a.id !== alloc.id),
      x: e.clientX + 12, y: e.clientY - 10,
    })
  }, [conflicts])

  const handleBarMove = useCallback((e: React.MouseEvent) => {
    setTooltip(prev => prev ? { ...prev, x: e.clientX + 12, y: e.clientY - 10 } : null)
  }, [])

  const handleBarLeave = useCallback(() => setTooltip(null), [])

  // ---- Today line ----
  const todayLineLeft = useMemo(() => {
    const diff = (today.getTime() - startDate.getTime()) / 86400000
    if (diff < 0 || diff >= visibleDays) return null
    return diff * cellWidth + cellWidth / 2
  }, [today, startDate, visibleDays, cellWidth])

  // ---- Date label ----
  const dateLabel = useMemo(() => {
    const s = `${MONTH_NAMES_DE[startDate.getMonth()]} ${startDate.getFullYear()}`
    if (startDate.getMonth() !== endDate.getMonth()) {
      return `${s} - ${MONTH_SHORT_DE[endDate.getMonth()]} ${endDate.getFullYear()}`
    }
    return s
  }, [startDate, endDate])

  // ============================================================================
  // Render
  // ============================================================================

  return (
    <div className="dispositionPage">
      <div className="dispoHeader">
        <div className="dispoHeaderLeft">
          <h1 className="dispoTitle">Disposition</h1>
          <p className="dispoSubtitle">Welche Geräte wann in welchem Projekt gebraucht werden</p>
        </div>
        <div className="dispoHeaderActions">
          <button className="dispoBtn dispoBtnSecondary" onClick={() => navigate('/equipment/timeline')}>Equipment-Zeitleiste</button>
          <button className="dispoBtn dispoBtnPrimary" onClick={() => navigate('/projects/new')}>+ Neues Projekt</button>
        </div>
      </div>

      <div className="dispoStats">
        <div className="dispoStatCard"><span className="dispoStatValue">{total}</span><span className="dispoStatLabel">Equipment</span></div>
        <div className="dispoStatCard"><span className="dispoStatValue dispoStatAllocated">{stats.allocated}</span><span className="dispoStatLabel">Zugeordnet</span></div>
        <div className="dispoStatCard"><span className="dispoStatValue dispoStatAvailable">{stats.available}</span><span className="dispoStatLabel">Durchgehend verfügbar</span></div>
        <div className={`dispoStatCard ${stats.conflictCount > 0 ? 'dispoStatCardConflict' : ''}`}><span className="dispoStatValue dispoStatConflict">{stats.conflictCount}</span><span className="dispoStatLabel">Konflikte</span></div>
      </div>

      <div className="dispoToolbar">
        <div className="dispoDateNav">
          <button className="dispoNavBtn" onClick={goPrev} title="Zurück" aria-label="Zeitraum zurück">&#9664;</button>
          <button className="dispoNavBtn dispoNavBtnActive" onClick={goToday}>Heute</button>
          <button className="dispoNavBtn" onClick={goNext} title="Vorwärts" aria-label="Zeitraum vor">&#9654;</button>
          <span className="dispoDateDisplay">{dateLabel}</span>
        </div>
        <div className="dispoSearchWrap">
          <input type="text" className="dispoSearch" placeholder="Name, SKU oder Barcode suchen..." aria-label="Equipment suchen" value={term} onChange={e => setTerm(e.target.value)} />
          {term && <button className="dispoSearchClear" aria-label="Suche leeren" onClick={() => setTerm('')}>&#10005;</button>}
        </div>
        <div className="dispoViewToggle">
          <button className={`dispoViewBtn ${viewMode === 'week' ? 'dispoViewBtnActive' : ''}`} onClick={() => setViewMode('week')}>Wochen</button>
          <button className={`dispoViewBtn ${viewMode === 'month' ? 'dispoViewBtnActive' : ''}`} onClick={() => setViewMode('month')}>Monate</button>
        </div>
      </div>

      {error ? (
        <div className="dispoEmpty" role="alert">
          <div className="dispoEmptyText">Die verbindlichen Zuweisungen konnten nicht geladen werden.</div>
          <p>{rentalError(error)} Es wird keine unbestätigte Disposition angezeigt.</p>
          <button className="dispoBtn dispoBtnPrimary" onClick={retry}>Erneut laden</button>
        </div>
      ) : isLoading ? (
        <div className="dispoLoading"><div className="dispoSpinner" /><p>Disposition wird geladen...</p></div>
      ) : rows.length === 0 && searching ? (
        <div className="dispoEmpty"><div className="dispoEmptyText">Kein Equipment zur Suche gefunden</div></div>
      ) : rows.length === 0 ? (
        <div className="dispoEmpty">
          <div className="dispoEmptyIcon">&#128230;</div>
          <div className="dispoEmptyText">Noch kein Equipment vorhanden</div>
          <button className="dispoBtn dispoBtnPrimary" onClick={() => navigate('/equipment/new')}>Erstes Equipment anlegen</button>
        </div>
      ) : (
        <div className="dispoTimeline">
          <div className="dispoSidebar">
            <div className="dispoSidebarHeader">Equipment</div>
            <div className="dispoSidebarBody" ref={sidebarBodyRef}>
              {rows.map(row => {
                if (row.type === 'category') {
                  return (<div key={`cat-${row.catId}`} className="dispoCatHeader"><span className="dispoCatName">{row.name}</span><span className="dispoCatCount">{row.count}</span></div>)
                }
                const hasConflict = conflicts.has(row.eq.id)
                return (
                  <div key={`eq-${row.eq.id}`} className={`dispoEqRow ${hasConflict ? 'dispoEqRowConflict' : ''}`} onClick={() => navigate(`/equipment/${row.eq.id}`)} title={row.eq.name}>
                    <span className="dispoEqName">{row.eq.name}</span>
                    {hasConflict && <span className="dispoEqConflictDot" />}
                  </div>
                )
              })}
            </div>
          </div>

          <div className="dispoGrid">
            <div className="dispoGridHeader" ref={gridHeaderRef}>
              <div className="dispoGridHeaderInner">
                {dates.map((date, idx) => (
                  <div key={idx} className={`dispoDateCol ${isWeekend(date) ? 'dispoDateColWeekend' : ''} ${isSameDay(date, today) ? 'dispoDateColToday' : ''}`} style={{ width: cellWidth }}>
                    <span className="dispoDayName">{DAY_NAMES_DE[date.getDay()]}</span>
                    <span className="dispoDayNum">{date.getDate()}</span>
                    {(idx === 0 || date.getDate() === 1) && <span className="dispoDayMonth">{MONTH_SHORT_DE[date.getMonth()]}</span>}
                  </div>
                ))}
              </div>
            </div>

            <div className="dispoGridBody" ref={gridBodyRef}>
              <div className="dispoGridBodyInner" style={{ width: visibleDays * cellWidth }}>
                {todayLineLeft !== null && <div className="dispoTodayLine" style={{ left: todayLineLeft }} />}
                {rows.map(row => {
                  if (row.type === 'category') {
                    return (<div key={`catrow-${row.catId}`} className="dispoCatRow">{dates.map((date, dIdx) => (<div key={dIdx} className={`dispoCell ${isWeekend(date) ? 'dispoCellWeekend' : ''}`} style={{ width: cellWidth, height: 28 }} />))}</div>)
                  }
                  const eqAllocs = allocationsByEquipment.get(row.eq.id) || []
                  return (
                    <div key={`row-${row.eq.id}`} className={`dispoRow ${conflicts.has(row.eq.id) ? 'dispoRowConflict' : ''}`}>
                      {dates.map((date, dIdx) => (<div key={dIdx} className={`dispoCell ${isWeekend(date) ? 'dispoCellWeekend' : ''} ${isSameDay(date, today) ? 'dispoCellToday' : ''}`} style={{ width: cellWidth, height: 40 }} />))}
                      {eqAllocs.map(alloc => {
                        const s = getBarStyle(alloc)
                        if (!s) return null
                        return (
                          <div key={alloc.id} className={`dispoBar ${conflictAllocIds.has(alloc.id) ? 'dispoBarConflict' : ''}`} style={s}
                            onClick={e => { e.stopPropagation(); navigate(`/projects/${alloc.projectId}`) }}
                            onMouseEnter={e => handleBarHover(e, alloc)} onMouseMove={handleBarMove} onMouseLeave={handleBarLeave}>
                            <span className="dispoBarLabel">{[alloc.projectName, alloc.times].filter(Boolean).join(' · ')}</span>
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
      {!error && total > planningPageSize && <p className="dispoSubtitle">Zugeordnet, verfügbar und Konflikte beziehen sich auf das angezeigte Equipment. Alle Fehlmengen zeigt die Engpass-Seite.</p>}

      {legend.length > 0 && (
        <div className="dispoLegend">
          <span className="dispoLegendTitle">Projekte:</span>
          {legend.map(p => (
            <div key={p.projectId} className="dispoLegendItem" onClick={() => navigate(`/projects/${p.projectId}`)}>
              <span className="dispoLegendDot" style={{ backgroundColor: p.color }} />
              <span className="dispoLegendName">{p.projectName}</span>
            </div>
          ))}
        </div>
      )}

      {tooltip && (
        <div className="dispoTooltip" style={{ left: tooltip.x, top: tooltip.y }}>
          <div className="dispoTooltipProject" style={{ borderLeftColor: tooltip.allocation.color }}>
            <strong>{tooltip.allocation.projectName}</strong>
            {tooltip.allocation.clientName && <span className="dispoTooltipClient">{tooltip.allocation.clientName}</span>}
          </div>
          <div className="dispoTooltipDates">
            {tooltip.allocation.period}
            {tooltip.allocation.overdue && ' · Rückgabe überfällig'}
          </div>
          {tooltip.conflict && tooltip.conflict.length > 0 && (
            <div className="dispoTooltipConflict">
              <span className="dispoTooltipConflictLabel">Konflikt mit:</span>
              {tooltip.conflict.map(c => <span key={c.id} className="dispoTooltipConflictName">{c.projectName}</span>)}
            </div>
          )}
        </div>
      )}
    </div>
  )
}

export default DispositionPage
