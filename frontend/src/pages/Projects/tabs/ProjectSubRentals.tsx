import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { formatPrice } from '../../../services/federation'
import { loanKeys, loanService } from '../../../services/loans'
import { wireError } from '../../../services/moduleWire'
import { usePermissions } from '../../../services/roles'
import type { LoanEntry } from '../../../types/loan'
import type { Project } from '../../../types/project'
import { LoanDetail } from '../../Federation/loans/LoanDetail'
import { LoanTable } from '../../Federation/loans/LoanTable'
import { PartnerSearch } from '../../Federation/loans/PartnerSearch'
import { StaffRequest } from '../../Federation/loans/StaffRequest'
import { SubRentalDetail } from '../../Federation/SubRentalDetail'
import { SubRentalForm } from '../../Federation/SubRentalForm'
import '../../../styles/modulePage.scss'

const AGREED = ['approved', 'received', 'returned', 'confirmed', 'out', 'returning', 'closed']

const goods = {
  area: 'Zumietungen', lent: 'Verleih an eine Partnerfirma', borrowed: 'Zumietungen von Partnerfirmen', ask: 'Beim Partner suchen',
  loading: 'Zumietungen werden geladen…', failed: 'Zumietungen konnten nicht geladen werden.', none: 'Für dieses Projekt wird nichts zugemietet.',
}
const people: typeof goods = {
  area: 'Personal von Partnern', lent: 'Personal für eine Partnerfirma', borrowed: 'Personal von Partnerfirmen', ask: 'Personal anfragen',
  loading: 'Anfragen werden geladen…', failed: 'Die Anfragen konnten nicht geladen werden.', none: 'Für dieses Projekt ist kein Personal bei Partnern angefragt.',
}

/** Was für dieses Projekt von Partnerfirmen kommt, oder das Projekt ist selbst ein Verleih an einen Partner. Geräte und Personal stehen in ihrem eigenen Reiter. */
export function ProjectSubRentals({ project, staff = false }: { project: Project; staff?: boolean }) {
  const words = staff ? people : goods
  const { manage } = usePermissions()
  const [creating, setCreating] = useState(false), [asking, setAsking] = useState(false), [selected, setSelected] = useState<LoanEntry | null>(null)
  const rentals = useQuery({ queryKey: loanKeys.project(project.id), queryFn: () => loanService.forProject(project.id) })
  const rows = (rentals.data ?? []).filter(entry => entry.staff === staff), lent = rows.filter(entry => entry.role === 'lender'), borrowed = rows.filter(entry => entry.role === 'borrower')
  const agreed = borrowed.filter(entry => AGREED.includes(entry.status)).reduce((sum, entry) => sum + (entry.total ?? 0), 0)

  return (
    <section className="module-ui" aria-label={words.area}>
      {lent.length > 0 && <>
        <div className="module-head"><h3>{words.lent}</h3></div>
        <LoanTable entries={lent} showProject={false} onOpen={setSelected} />
      </>}
      <div className="module-head">
        <h3>{words.borrowed}</h3>
        {manage && <div className="module-actions">
          {!staff && <button type="button" className="btn btn--secondary" onClick={() => setCreating(true)}>Zumietung anlegen</button>}
          <button type="button" className="btn btn--secondary" onClick={() => setAsking(true)}>{words.ask}</button>
        </div>}
      </div>
      {rentals.isPending ? <p className="module-hint">{words.loading}</p>
        : rentals.error ? <p className="module-alert">{words.failed} {wireError(rentals.error)}</p>
        : borrowed.length === 0 ? <p className="module-hint">{words.none}</p>
        : <>
            <LoanTable entries={borrowed} showProject={false} onOpen={setSelected} />
            {agreed > 0 && <p className="module-hint">Zugesagte Kosten: {formatPrice(agreed)} netto. Ins Projektergebnis zählen sie erst, wenn die Rechnung der Partnerfirma als Ausgabe erfasst ist.</p>}
          </>}
      {creating && <SubRentalForm preset={{ item_description: '', quantity: 1, start_date: project.start_date?.slice(0, 10), end_date: project.end_date?.slice(0, 10), project: { id: project.id, name: project.name } }} onClose={() => setCreating(false)} onSaved={() => setCreating(false)} />}
      {asking && (staff ? <StaffRequest project={project} onClose={() => setAsking(false)} onSent={() => void rentals.refetch()} /> : <PartnerSearch preset={{ project }} onClose={() => setAsking(false)} />)}
      {selected?.source === 'manual' && <SubRentalDetail id={selected.id} onClose={() => setSelected(null)} />}
      {selected?.source === 'loan' && <LoanDetail id={selected.id} onClose={() => setSelected(null)} />}
    </section>
  )
}
