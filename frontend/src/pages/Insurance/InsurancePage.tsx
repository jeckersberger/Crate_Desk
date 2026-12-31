import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useNavigate, useSearchParams } from 'react-router-dom'
import EmptyState from '../../components/EmptyState/EmptyState'
import ErrorState from '../../components/ErrorState/ErrorState'
import { canManageInsurance, EXPIRY_WARNING_DAYS, formatCents, insuranceApi, insuranceError, policyState } from '../../services/insurance'
import { useAuthStore } from '../../stores/authStore'
import { isFinished, type InsurancePolicy } from '../../types/insurance'
import { ClaimCard, coverageLabel, DetailRow, expiryText, PolicyStateBadge } from './insuranceViews'
import { PolicyDetail } from './PolicyDetail'
import { PolicyFormModal } from './PolicyFormModal'
import './Insurance.scss'

function Overview() {
  const { data, isLoading, error, refetch } = useQuery({ queryKey: ['insurance', 'summary'], queryFn: insuranceApi.summary })
  if (error) return <ErrorState compact title="Übersicht konnte nicht geladen werden" description={insuranceError(error)} onRetry={() => void refetch()} />
  if (isLoading || !data) return <p role="status">Übersicht wird geladen…</p>
  const cards = [
    ['Aktive Policen', data.policies_active, `von ${data.policies_total} gesamt, ${data.policies_expired} abgelaufen`],
    ['Laufen bald ab', data.policies_expiring, `in den nächsten ${EXPIRY_WARNING_DAYS} Tagen`],
    ['Versicherte Geräte', data.insured_equipment, 'in aktiven Policen'],
    ['Jahresprämien', formatCents(data.annual_premium), 'aktive Policen'],
    ['Offene Schadensfälle', data.claims_open, `${data.claims_reported} neu gemeldet`],
    ['Schäden dieses Jahr', formatCents(data.damage_this_year), data.claims_this_year === 1 ? '1 Schadensfall' : `${data.claims_this_year} Schadensfälle`],
    ['Bewilligt, noch offen', formatCents(data.approved_outstanding), 'Auszahlung steht aus'],
    ['Ausgezahlt dieses Jahr', formatCents(data.paid_this_year), 'abgeschlossene Schadensfälle'],
  ] as const
  return (
    <dl className="insurance-stats" aria-label="Übersicht">
      {cards.map(([label, value, detail]) => (
        <div key={label} className="insurance-stat"><dt>{label}</dt><dd>{value}</dd><dd className="insurance-stat__detail">{detail}</dd></div>
      ))}
    </dl>
  )
}

function PolicyCard({ policy, onOpen }: { policy: InsurancePolicy; onOpen: () => void }) {
  return (
    <article className="insurance-card">
      <header className="insurance-card__header"><h3>{policy.name}</h3><PolicyStateBadge policy={policy} /></header>
      <dl>
        <DetailRow label="Versicherungsart">{coverageLabel(policy.coverage_type)}</DetailRow>
        <DetailRow label="Versicherer">{policy.provider || 'Nicht angegeben'}</DetailRow>
        <DetailRow label="Policennummer">{policy.policy_number || 'Nicht angegeben'}</DetailRow>
        <DetailRow label="Deckungssumme">{formatCents(policy.coverage_amount)}</DetailRow>
        <DetailRow label="Selbstbeteiligung">{formatCents(policy.deductible)}</DetailRow>
        <DetailRow label="Jahresprämie">{formatCents(policy.premium)}</DetailRow>
        <DetailRow label="Ende">{expiryText(policy)}</DetailRow>
      </dl>
      <button type="button" className="btn btn--sm btn--secondary" onClick={onOpen}>Police und Geräte ansehen</button>
    </article>
  )
}

function InsurancePage() {
  const navigate = useNavigate()
  const canEdit = canManageInsurance(useAuthStore(state => state.token))
  // Auswahl in der Adresse, damit sie Neuladen und Zurück übersteht.
  const [params, setParams] = useSearchParams()
  const [creating, setCreating] = useState(false)
  const policies = useQuery({ queryKey: ['insurance', 'policies'], queryFn: insuranceApi.listPolicies })
  const claims = useQuery({ queryKey: ['insurance', 'claims'], queryFn: () => insuranceApi.listClaims() })

  const policyId = params.get('policy')
  if (policyId) return <PolicyDetail key={policyId} id={policyId} canEdit={canEdit} onBack={() => setParams({})} />

  const tab = params.get('tab') === 'open' || params.get('tab') === 'finished' ? params.get('tab') : 'policies'
  const open = claims.data?.filter(claim => !isFinished(claim.status))
  const finished = claims.data?.filter(claim => isFinished(claim.status))
  const expiring = (policies.data ?? []).filter(policy => policyState(policy) === 'expiring')
    .sort((a, b) => a.end_date!.localeCompare(b.end_date!))
  const count = (items?: unknown[]) => items ? ` (${items.length})` : ''
  const tabs = [
    ['policies', `Policen${count(policies.data)}`], ['open', `Offene Schadensfälle${count(open)}`], ['finished', `Abgeschlossene Schadensfälle${count(finished)}`],
  ] as const
  const active = tab === 'policies' ? policies : claims
  const shownClaims = tab === 'open' ? open : finished

  return (
    <div className="insurance-page">
      <div className="page-header">
        <div>
          <h1 className="page-title">Versicherung</h1>
          <p className="page-subtitle">Policen, versicherte Geräte und Schadensfälle</p>
        </div>
        {canEdit && (
          <div className="insurance-actions">
            <button type="button" className="btn btn--primary" onClick={() => setCreating(true)}>+ Neue Police</button>
            <button type="button" className="btn btn--secondary" onClick={() => navigate('/insurance/new-claim')}>+ Neuer Schadensfall</button>
          </div>
        )}
      </div>

      <Overview />

      {expiring.length > 0 && (
        <section className="insurance-alert insurance-alert--warning" aria-label="Bald ablaufende Policen">
          <strong>Bald ablaufende Policen</strong>
          <ul>
            {expiring.map(policy => (
              <li key={policy.id}><button type="button" className="insurance-link" onClick={() => setParams({ policy: policy.id })}>{policy.name}</button>: {expiryText(policy)}</li>
            ))}
          </ul>
        </section>
      )}

      <div className="insurance-tabs" role="group" aria-label="Ansicht">
        {tabs.map(([key, label]) => (
          <button key={key} type="button" className={`insurance-tab ${tab === key ? 'insurance-tab--active' : ''}`} aria-pressed={tab === key}
            onClick={() => setParams(key === 'policies' ? {} : { tab: key })}>{label}</button>
        ))}
      </div>

      {active.isLoading ? <p role="status">Daten werden geladen…</p>
        : active.error ? <ErrorState title={tab === 'policies' ? 'Policen konnten nicht geladen werden' : 'Schadensfälle konnten nicht geladen werden'} description={insuranceError(active.error)} onRetry={() => void active.refetch()} />
          : tab === 'policies'
            ? policies.data?.length
              ? <div className="insurance-grid">{policies.data.map(policy => <PolicyCard key={policy.id} policy={policy} onOpen={() => setParams({ policy: policy.id })} />)}</div>
              : <EmptyState title="Noch keine Policen" description="Lege deine Versicherungen an, um Geräte zuzuordnen und Schadensfälle zu melden."
                actionLabel={canEdit ? 'Erste Police anlegen' : undefined} onAction={() => setCreating(true)} />
            : shownClaims?.length
              ? <div className="insurance-grid">{shownClaims.map(claim => <ClaimCard key={claim.id} claim={claim} policy={policies.data?.find(policy => policy.id === claim.policy_id)} />)}</div>
              : <EmptyState title={tab === 'open' ? 'Keine offenen Schadensfälle' : 'Keine abgeschlossenen Schadensfälle'}
                description={tab === 'open' ? 'Neu gemeldete Schäden erscheinen hier.' : 'Ausgezahlte und abgelehnte Schadensfälle erscheinen hier.'} />}

      {creating && <PolicyFormModal onClose={() => setCreating(false)} onSaved={policy => { setCreating(false); setParams({ policy: policy.id }) }} />}
    </div>
  )
}

export default InsurancePage
