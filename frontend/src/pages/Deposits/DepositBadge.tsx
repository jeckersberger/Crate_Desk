import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { DEPOSIT_STATUS_LABELS, type DepositStatus } from '../../types/deposit'

const badges: Record<DepositStatus, string> = { open: 'pending', partial: 'partial', held: 'sent', settled: 'paid' }
export const DepositBadge = ({ status }: { status: DepositStatus }) => <StatusBadge status={badges[status]} label={DEPOSIT_STATUS_LABELS[status]} />
