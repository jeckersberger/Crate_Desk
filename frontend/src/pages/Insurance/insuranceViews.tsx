import type { ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { daysUntil, formatCents, policyState, type PolicyState } from '../../services/insurance'
import { displayCalendarDate } from '../../services/projectReads'
import { claimStatusLabels, coverageTypes, damageTypes, type ClaimStatus, type InsuranceClaim, type InsurancePolicy } from '../../types/insurance'

const stateLabels: Record<PolicyState, string> = {
  active: 'Aktiv', expiring: 'Läuft bald ab', expired: 'Abgelaufen', upcoming: 'Beginnt später', ended: 'Beendet',
}

export const coverageLabel = (type: string) => coverageTypes[type] || type
export const damageLabel = (type: string) => damageTypes[type] || type
export const displayDate = (date?: string) => date ? displayCalendarDate(date) : 'Nicht angegeben'
export const claimTitle = (claim: InsuranceClaim) => claim.claim_number ? `Schadensfall ${claim.claim_number}` : `Schadensfall vom ${displayDate(claim.incident_date ?? new Date(claim.filed_at).toLocaleDateString('sv-SE'))}`

export function policyLabel(policy: InsurancePolicy): string {
  const details = [policy.provider, policy.policy_number].filter(Boolean).join(', ')
  const state = policyState(policy)
  return `${policy.name}${details ? ` (${details})` : ''}${state === 'active' || state === 'expiring' ? '' : ` – ${stateLabels[state]}`}`
}

export function PolicyStateBadge({ policy }: { policy: InsurancePolicy }) {
  const state = policyState(policy)
  return <span className={`insurance-badge insurance-badge--${state}`}>{stateLabels[state]}</span>
}

export function ClaimStatusBadge({ status }: { status: ClaimStatus }) {
  return <span className={`insurance-badge insurance-badge--${status}`}>{claimStatusLabels[status]}</span>
}

export function DetailRow({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="detail-row">
      <dt>{label}</dt>
      <dd>{children}</dd>
    </div>
  )
}

export function expiryText(policy: InsurancePolicy): string {
  if (!policy.end_date) return 'Unbefristet'
  const days = daysUntil(policy.end_date)
  if (policyState(policy) !== 'expiring') return displayDate(policy.end_date)
  return `${displayDate(policy.end_date)} (${days === 0 ? 'heute' : days === 1 ? 'morgen' : `in ${days} Tagen`})`
}

export function ClaimCard({ claim, policy }: { claim: InsuranceClaim; policy?: InsurancePolicy }) {
  const navigate = useNavigate()
  return (
    <article className="insurance-card">
      <header className="insurance-card__header">
        <h3>{claimTitle(claim)}</h3>
        <ClaimStatusBadge status={claim.status} />
      </header>
      <p className="insurance-card__description">{claim.description}</p>
      <dl>
        {policy && <DetailRow label="Police">{policy.name}</DetailRow>}
        {claim.equipment_id && <DetailRow label="Gerät">{claim.equipment_name || 'Name nicht gespeichert'}</DetailRow>}
        {claim.project_id && <DetailRow label="Projekt">{claim.project_name || 'Name nicht gespeichert'}</DetailRow>}
        <DetailRow label="Schadensdatum">{displayDate(claim.incident_date)}</DetailRow>
        <DetailRow label="Schadenshöhe">{formatCents(claim.damage_amount)}</DetailRow>
        {claim.approved_amount !== undefined && <DetailRow label="Bewilligt">{formatCents(claim.approved_amount)}</DetailRow>}
        {claim.paid_amount !== undefined && <DetailRow label="Ausgezahlt">{formatCents(claim.paid_amount)}</DetailRow>}
      </dl>
      <button type="button" className="btn btn--sm btn--secondary" onClick={() => navigate(`/insurance/claims/${claim.id}`)}>Details ansehen</button>
    </article>
  )
}
