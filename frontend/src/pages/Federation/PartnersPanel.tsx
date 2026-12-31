import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Building2 } from 'lucide-react'
import EmptyState from '../../components/EmptyState/EmptyState'
import ErrorState from '../../components/ErrorState/ErrorState'
import { Input } from '../../components/Form/Input'
import { SkeletonCard } from '../../components/Skeleton/SkeletonLoader'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { canAdministerStock, canManageStock } from '../../services/equipmentStock'
import { federationService } from '../../services/federation'
import { connectionKeys, federationConnections } from '../../services/federationConnections'
import { wireError } from '../../services/moduleWire'
import { useAuthStore } from '../../stores/authStore'
import { partnerStatusLabels, type Partner } from '../../types/federation'
import { InviteDialog } from './connection/InviteDialog'
import { JoinDialog } from './connection/JoinDialog'
import { OpenInvitations } from './connection/OpenInvitations'
import { PartnerConnection } from './connection/PartnerConnection'
import { ProfileDialog } from './connection/ProfileDialog'
import { PartnerForm } from './PartnerForm'
import './connection/connections.scss'

type ConnectionDialog = { kind: 'invite'; partnerId: string } | { kind: 'join' } | { kind: 'profile' }
const REFRESH = 20_000 // die andere Seite kann jederzeit annehmen oder trennen

export function PartnersPanel() {
  const token = useAuthStore(state => state.token)
  const canManage = canManageStock(token), canConnect = canAdministerStock(token)
  const [search, setSearch] = useState('')
  const [editing, setEditing] = useState<Partner | 'new' | null>(null)
  const [dialog, setDialog] = useState<ConnectionDialog | null>(null)
  const partners = useQuery({ queryKey: ['federation', 'partners'], queryFn: federationService.partners, refetchInterval: canManage && REFRESH })
  const connections = useQuery({ queryKey: connectionKeys.list, queryFn: federationConnections.list, enabled: canManage, refetchInterval: REFRESH })

  if (partners.isPending) return <SkeletonCard count={3} />
  if (partners.error) return <ErrorState title="Partnerfirmen konnten nicht geladen werden" description={wireError(partners.error)} onRetry={() => void partners.refetch()} />

  const term = search.trim().toLocaleLowerCase('de')
  const visible = partners.data.filter(partner => `${partner.partner_name} ${partner.contact_name} ${partner.email} ${partner.address}`.toLocaleLowerCase('de').includes(term))
  const connectionOf = (partner: Partner) => connections.data?.find(item => item.id === partner.id)
  const free = partners.data.filter(partner => partner.status === 'active' && (connectionOf(partner)?.state ?? 'disconnected') === 'disconnected')
  return (
    <>
      <div className="module-head">
        <p className="module-hint">Kontaktdaten der Verleiher, bei denen Sie Material zumieten. Nutzt eine Partnerfirma auch CrateDesk, lassen sich beide Systeme verbinden.</p>
        <div className="module-actions partner-tools">
          {canConnect && <button type="button" className="btn btn--secondary" onClick={() => setDialog({ kind: 'profile' })}>Eigene Angaben</button>}
          {canConnect && <button type="button" className="btn btn--secondary" onClick={() => setDialog({ kind: 'join' })}>Einladung einfügen</button>}
          {canConnect && <button type="button" className="btn btn--secondary" onClick={() => setDialog({ kind: 'invite', partnerId: '' })}>Partner einladen</button>}
          {canManage && <button type="button" className="btn btn--primary" onClick={() => setEditing('new')}>Partnerfirma anlegen</button>}
        </div>
      </div>
      {connections.error && <div className="module-alert" role="alert">Der Stand der Verbindungen konnte nicht geladen werden. {wireError(connections.error)}</div>}
      {canManage && <OpenInvitations canChange={canConnect} />}
      {partners.data.length === 0
        ? <EmptyState icon={Building2} title="Noch keine Partnerfirmen" description="Legen Sie einen Verleiher an, um Zumietungen zu erfassen." />
        : <>
            <Input id="partner-search" type="search" label="Partnerfirma suchen" value={search} onChange={event => setSearch(event.target.value)} />
            {visible.length === 0 && <p className="module-hint">Keine Partnerfirma passt zur Suche.</p>}
            <div className="module-cards">
              {visible.map(partner => (
                <article key={partner.id} className={`module-card ${partner.status === 'active' ? '' : 'module-card--muted'}`} aria-label={partner.partner_name}>
                  <div className="module-head">
                    <h3>{partner.partner_name}</h3>
                    <StatusBadge status={partner.status} label={partnerStatusLabels[partner.status]} size="sm" />
                  </div>
                  {partner.contact_name && <p>{partner.contact_name}</p>}
                  {partner.phone && <a href={`tel:${partner.phone.replace(/[^+\d]/g, '')}`}>{partner.phone}</a>}
                  {partner.email && <a href={`mailto:${encodeURIComponent(partner.email)}`}>{partner.email}</a>}
                  {partner.partner_url && <a href={partner.partner_url} target="_blank" rel="noreferrer">{partner.partner_url}</a>}
                  {partner.address && <p className="module-hint module-text">{partner.address}</p>}
                  {partner.notes && <p className="module-hint module-text">{partner.notes}</p>}
                  {connections.data && <PartnerConnection partner={partner} connection={connectionOf(partner)} canChange={canConnect} onInvite={() => setDialog({ kind: 'invite', partnerId: partner.id })} />}
                  {canManage && (
                    <div className="module-actions">
                      <button type="button" className="btn btn--secondary btn--sm" onClick={() => setEditing(partner)}>Bearbeiten</button>
                    </div>
                  )}
                </article>
              ))}
            </div>
          </>}
      {dialog?.kind === 'invite' && <InviteDialog free={free} partnerId={dialog.partnerId} onJoin={() => setDialog({ kind: 'join' })} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'join' && <JoinDialog free={free} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'profile' && <ProfileDialog onClose={() => setDialog(null)} />}
      {editing && <PartnerForm partner={editing === 'new' ? undefined : editing} onClose={() => setEditing(null)} />}
    </>
  )
}
