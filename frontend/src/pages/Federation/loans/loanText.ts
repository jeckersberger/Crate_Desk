import { counted, formatMoney } from '../../../services/finance'
import { loanStatusLabels, type Loan, type LoanEntry, type LoanLine, type LoanRole, type LoanStatus } from '../../../types/loan'
import { subRentalStatusLabels } from '../../../types/federation'

interface Standing { role: LoanRole; status: string; wish: boolean; proposal: boolean }
const colors: Record<string, string> = { requested: 'pending', confirmed: 'confirmed', out: 'checked_out', returning: 'partial', closed: 'completed', declined: 'rejected', withdrawn: 'archived' }

/** Kurzer Stand, der auch sagt, wer gerade am Zug ist. */
export function standing({ role, status, wish, proposal }: Standing): { label: string; badge: string } {
  if (proposal) return role === 'borrower' ? { label: 'Änderung vorgeschlagen', badge: 'inquiry' } : { label: 'Wartet auf Antwort', badge: 'inquiry' }
  if (role === 'lender' && wish) return { label: status === 'requested' ? 'Neue Anfrage' : 'Änderung gewünscht', badge: 'overdue' }
  return { label: loanStatusLabels[status as LoanStatus] ?? status, badge: colors[status] ?? 'draft' }
}
export const entryStanding = (entry: LoanEntry) => entry.source === 'manual'
  ? { label: subRentalStatusLabels[entry.status as keyof typeof subRentalStatusLabels] ?? entry.status, badge: entry.status }
  : standing({ role: entry.role, status: entry.status, wish: entry.wish_open, proposal: entry.proposal })
export const loanStanding = (loan: Loan) => standing({ role: loan.role, status: loan.status, wish: !!loan.wish, proposal: !!loan.proposal })

/** Geräte sind gerade beim Leihenden. */
export const isOut = (entry: Pick<LoanEntry, 'status'>) => ['out', 'returning', 'received'].includes(entry.status)
export const isLate = (entry: Pick<LoanEntry, 'status' | 'until'>) => isOut(entry) && !!entry.until && Date.parse(entry.until) < Date.now()

export const priceText = (price: number | null, manage = true) => price === null ? manage ? 'auf Anfrage' : '—' : formatMoney(price)
/** „3 Stück“ oder „2 Personen“. */
export const quantityText = (line: Pick<LoanLine, 'kind' | 'quantity' | 'unit'>, quantity = line.quantity) => line.kind === 'staff' ? counted(quantity, 'Person', 'Personen') : `${quantity} ${line.unit}`
export const piecesText = (line: Pick<LoanLine, 'pieces' | 'unit'>) => line.pieces > 1 ? `je ${line.pieces} Teile` : ''
