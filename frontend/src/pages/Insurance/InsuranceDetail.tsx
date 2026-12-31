import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from 'react-router-dom'
import ErrorState from '../../components/ErrorState/ErrorState'
import { Modal } from '../../components/Modal/Modal'
import { canManageInsurance, formatCents, insuranceApi, insuranceError } from '../../services/insurance'
import { useAuthStore } from '../../stores/authStore'
import { claimStatusLabels, claimSteps, isFinished, type ClaimEvent, type ClaimStatus, type InsuranceClaim } from '../../types/insurance'
import { toast } from '../../utils/toasts'
import { ClaimActions } from './ClaimActions'
import { ClaimForm, type ClaimFormValues } from './ClaimForm'
import { ClaimNotes } from './ClaimNotes'
import { claimTitle, ClaimStatusBadge, damageLabel, DetailRow, displayDate, policyLabel } from './insuranceViews'
import './Insurance.scss'

function Progress({ status, history }: { status: ClaimStatus; history?: ClaimEvent[] }) {
  // Nach einer Ablehnung zeigt der Verlauf, bis zu welchem Schritt der Fall gekommen war.
  const reached = status === 'rejected' ? history?.[history.length - 1]?.from_status || 'reported' : status
  const current = claimSteps.findIndex(step => step === reached)
  return (
    <ol className="insurance-progress" aria-label="Bearbeitungsfortschritt">
      {claimSteps.map((step, index) => (
        <li key={step} className={index < current || status === 'closed' ? 'is-done' : index === current && status !== 'rejected' ? 'is-current' : index === current ? 'is-done' : ''} aria-current={step === status ? 'step' : undefined}>
          {claimStatusLabels[step]}
        </li>
      ))}
      {status === 'rejected' && <li className="is-rejected" aria-current="step">{claimStatusLabels.rejected}</li>}
    </ol>
  )
}

function History({ events }: { events: ClaimEvent[] }) {
  return (
    <ol className="insurance-history">
      {[...events].reverse().map(event => (
        <li key={event.id}>
          <strong>{event.from_status ? `${claimStatusLabels[event.from_status]} → ${claimStatusLabels[event.to_status]}` : claimStatusLabels[event.to_status]}</strong>
          <span>{new Date(event.changed_at).toLocaleString('de-DE', { dateStyle: 'medium', timeStyle: 'short' })}{event.changed_by_email && ` · ${event.changed_by_email}`}</span>
          {event.amount !== undefined && <span>Betrag: {formatCents(event.amount)}</span>}
          {event.notes && <span className="insurance-text">{event.notes}</span>}
        </li>
      ))}
    </ol>
  )
}

function EditClaim({ claim, onClose }: { claim: InsuranceClaim; onClose: () => void }) {
  const client = useQueryClient()
  const policies = useQuery({ queryKey: ['insurance', 'policies'], queryFn: insuranceApi.listPolicies })
  const save = useMutation({
    mutationFn: (values: ClaimFormValues) => insuranceApi.updateClaim(claim.id, values),
    onSuccess: async () => {
      toast.success('Schadensfall gespeichert')
      await client.invalidateQueries({ queryKey: ['insurance'] })
      onClose()
    },
  })
  return (
    <Modal isOpen onClose={save.isPending ? () => undefined : onClose} title="Schadensfall bearbeiten" size="lg">
      <ClaimForm claim={claim} policies={policies.data ?? []} busy={save.isPending} serverError={save.error ? insuranceError(save.error) : undefined}
        submitLabel="Schadensfall speichern" onSubmit={(_, values) => save.mutate(values)} onCancel={onClose} />
    </Modal>
  )
}

function InsuranceDetail() {
  const { id = '' } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const canEdit = canManageInsurance(useAuthStore(state => state.token))
  const [editing, setEditing] = useState(false)
  const { data: claim, isLoading, error, refetch } = useQuery({ queryKey: ['insurance', 'claim', id], queryFn: () => insuranceApi.getClaim(id) })
  const history = useQuery({ queryKey: ['insurance', 'claim-history', id], queryFn: () => insuranceApi.claimHistory(id) })
  const policy = useQuery({ queryKey: ['insurance', 'policy', claim?.policy_id], queryFn: () => insuranceApi.getPolicy(claim!.policy_id), enabled: !!claim })
  const back = <button type="button" className="btn btn--sm btn--secondary" onClick={() => navigate('/insurance')}>← Zurück zur Übersicht</button>

  if (isLoading) return <div className="insurance-page">{back}<p role="status">Schadensfall wird geladen…</p></div>
  if (error || !claim) return <div className="insurance-page">{back}<ErrorState title="Schadensfall konnte nicht geladen werden" description={insuranceError(error)} onRetry={() => void refetch()} /></div>

  return (
    <div className="insurance-page">
      <div className="page-header">
        <div>
          {back}
          <h1 className="page-title">{claimTitle(claim)}</h1>
          <p className="page-subtitle">Gemeldet am {new Date(claim.filed_at).toLocaleDateString('de-DE', { day: '2-digit', month: '2-digit', year: 'numeric' })}</p>
        </div>
        <ClaimStatusBadge status={claim.status} />
      </div>

      {claim.rejection_reason && <div className="insurance-alert"><strong>Abgelehnt:</strong> <span className="insurance-text">{claim.rejection_reason}</span></div>}

      <div className="detail-grid">
        <div className="detail-column">
          <section className="detail-card">
            <h2 className="detail-card__title">Bearbeitungsfortschritt</h2>
            <Progress status={claim.status} history={history.data} />
          </section>

          <section className="detail-card">
            <h2 className="detail-card__title">Schadensdaten</h2>
            <dl>
              <DetailRow label="Beschreibung"><span className="insurance-text">{claim.description}</span></DetailRow>
              <DetailRow label="Schadensart">{damageLabel(claim.damage_type)}</DetailRow>
              <DetailRow label="Schadensdatum">{displayDate(claim.incident_date)}</DetailRow>
              <DetailRow label="Schadennummer">{claim.claim_number || 'Noch nicht vergeben'}</DetailRow>
              <DetailRow label="Gerät">{claim.equipment_id ? <Link to={`/equipment/${claim.equipment_id}`}>{claim.equipment_name || 'Gerät öffnen'}</Link> : 'Ohne Zuordnung'}</DetailRow>
              <DetailRow label="Projekt">{claim.project_id ? <Link to={`/projects/${claim.project_id}`}>{claim.project_name || 'Projekt öffnen'}</Link> : 'Ohne Zuordnung'}</DetailRow>
            </dl>
            {canEdit && !isFinished(claim.status) && <div className="insurance-actions"><button type="button" className="btn btn--secondary" onClick={() => setEditing(true)}>Schadensfall bearbeiten</button></div>}
          </section>

          <ClaimNotes key={claim.id} claim={claim} canEdit={canEdit} />
        </div>

        <aside className="detail-column">
          {canEdit && <ClaimActions claim={claim} />}
          <section className="detail-card">
            <h2 className="detail-card__title">Beträge</h2>
            <dl>
              <DetailRow label="Schadenshöhe">{formatCents(claim.damage_amount)}</DetailRow>
              <DetailRow label="Gefordert">{claim.claim_amount ? formatCents(claim.claim_amount) : 'Noch offen'}</DetailRow>
              <DetailRow label="Bewilligt">{claim.approved_amount === undefined ? 'Noch offen' : formatCents(claim.approved_amount)}</DetailRow>
              <DetailRow label="Ausgezahlt">{claim.paid_amount === undefined ? 'Noch offen' : formatCents(claim.paid_amount)}</DetailRow>
            </dl>
          </section>

          <section className="detail-card">
            <h2 className="detail-card__title">Police</h2>
            {policy.data ? (
              <dl>
                <DetailRow label="Police"><Link to={`/insurance?policy=${policy.data.id}`}>{policyLabel(policy.data)}</Link></DetailRow>
                <DetailRow label="Deckungssumme">{formatCents(policy.data.coverage_amount)}</DetailRow>
                <DetailRow label="Selbstbeteiligung">{formatCents(policy.data.deductible)}</DetailRow>
              </dl>
            ) : policy.error ? <p role="alert">{insuranceError(policy.error)}</p> : <p>Police wird geladen…</p>}
          </section>

          <section className="detail-card">
            <h2 className="detail-card__title">Statusverlauf</h2>
            {history.data ? <History events={history.data} /> : history.error ? <ErrorState compact title="Verlauf konnte nicht geladen werden" description={insuranceError(history.error)} onRetry={() => void history.refetch()} /> : <p>Verlauf wird geladen…</p>}
          </section>
        </aside>
      </div>
      {editing && <EditClaim claim={claim} onClose={() => setEditing(false)} />}
    </div>
  )
}

export default InsuranceDetail
