import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import ErrorState from '../../components/ErrorState/ErrorState'
import { formatCents, insuranceApi, insuranceError } from '../../services/insurance'
import { ClaimCard, coverageLabel, DetailRow, displayDate, expiryText, PolicyStateBadge } from './insuranceViews'
import { InsuredEquipmentPanel } from './InsuredEquipmentPanel'
import { PolicyFormModal } from './PolicyFormModal'

export function PolicyDetail({ id, canEdit, onBack }: { id: string; canEdit: boolean; onBack: () => void }) {
  const navigate = useNavigate()
  const [editing, setEditing] = useState(false)
  const { data: policy, isLoading, error, refetch } = useQuery({ queryKey: ['insurance', 'policy', id], queryFn: () => insuranceApi.getPolicy(id) })
  const claims = useQuery({ queryKey: ['insurance', 'policy-claims', id], queryFn: () => insuranceApi.listClaims(id) })
  const back = <button type="button" className="btn btn--sm btn--secondary" onClick={onBack}>← Zurück zur Übersicht</button>

  if (isLoading) return <div className="insurance-page">{back}<p role="status">Police wird geladen…</p></div>
  if (error || !policy) return <div className="insurance-page">{back}<ErrorState title="Police konnte nicht geladen werden" description={insuranceError(error)} onRetry={() => void refetch()} /></div>

  return (
    <div className="insurance-page">
      <div className="page-header">
        <div>
          {back}
          <h1 className="page-title">{policy.name}</h1>
          <p className="page-subtitle">{[policy.provider, policy.policy_number].filter(Boolean).join(' · ')}</p>
        </div>
        <PolicyStateBadge policy={policy} />
      </div>

      <div className="detail-grid">
        <div className="detail-column">
          <InsuredEquipmentPanel policyId={policy.id} canEdit={canEdit} />
          <section className="detail-card">
            <h2 className="detail-card__title">Schadensfälle zu dieser Police</h2>
            {claims.isLoading ? <p>Schadensfälle werden geladen…</p>
              : claims.error ? <ErrorState compact title="Schadensfälle konnten nicht geladen werden" description={insuranceError(claims.error)} onRetry={() => void claims.refetch()} />
                : claims.data?.length ? <div className="insurance-grid">{claims.data.map(claim => <ClaimCard key={claim.id} claim={claim} />)}</div>
                  : <p>Zu dieser Police ist kein Schadensfall erfasst.</p>}
          </section>
        </div>

        <aside className="detail-column">
          <section className="detail-card">
            <h2 className="detail-card__title">Vertragsdaten</h2>
            <dl>
              <DetailRow label="Versicherungsart">{coverageLabel(policy.coverage_type)}</DetailRow>
              <DetailRow label="Beginn">{displayDate(policy.start_date)}</DetailRow>
              <DetailRow label="Ende">{expiryText(policy)}</DetailRow>
              <DetailRow label="Deckungssumme">{formatCents(policy.coverage_amount)}</DetailRow>
              <DetailRow label="Selbstbeteiligung">{formatCents(policy.deductible)}</DetailRow>
              <DetailRow label="Jahresprämie">{formatCents(policy.premium)}</DetailRow>
              {policy.notes && <DetailRow label="Notizen"><span className="insurance-text">{policy.notes}</span></DetailRow>}
            </dl>
            {canEdit && (
              <div className="insurance-actions">
                <button type="button" className="btn btn--secondary" onClick={() => setEditing(true)}>Police bearbeiten</button>
                <button type="button" className="btn btn--primary" onClick={() => navigate(`/insurance/new-claim?policy=${policy.id}`)}>Schadensfall melden</button>
              </div>
            )}
          </section>
        </aside>
      </div>
      {editing && <PolicyFormModal policy={policy} onClose={() => setEditing(false)} onSaved={() => setEditing(false)} />}
    </div>
  )
}
