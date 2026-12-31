import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { EXPENSE_STATUS_LABELS, type ExpenseStatus } from '../../types/expense'

/** Offene Zweifel am ausgelesenen Beleg stehen neben dem Status. */
export function ExpenseBadge({ status, doubtful = false }: { status: ExpenseStatus; doubtful?: boolean }) {
  return <>
    <StatusBadge status={status === 'approved' ? 'accepted' : status} label={EXPENSE_STATUS_LABELS[status]} />
    {doubtful && <> <StatusBadge status="offer_sent" label="Unsicher gelesen" /></>}
  </>
}
