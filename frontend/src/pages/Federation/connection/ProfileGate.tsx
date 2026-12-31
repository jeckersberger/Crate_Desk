import { useState, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import ErrorState from '../../../components/ErrorState/ErrorState'
import { SkeletonText } from '../../../components/Skeleton/SkeletonLoader'
import { connectionKeys, federationConnections } from '../../../services/federationConnections'
import { wireError } from '../../../services/moduleWire'
import type { OwnProfile } from '../../../types/federationConnection'
import { OwnProfileForm } from './OwnProfileForm'

/** Zeigt den Inhalt erst, wenn dieser Server Verbindungen kann und die eigenen Angaben vollständig sind. */
export function ProfileGate({ onClose, children }: { onClose: () => void; children: (profile: OwnProfile) => ReactNode }) {
  const client = useQueryClient()
  const profile = useQuery({ queryKey: connectionKeys.profile, queryFn: federationConnections.profile })
  if (profile.isPending) return <SkeletonText lines={4} />
  if (profile.error) return <ErrorState title="Eigene Angaben konnten nicht geladen werden" description={wireError(profile.error)} onRetry={() => void profile.refetch()} />
  if (profile.data.problem) return <Unavailable profile={profile.data} onClose={onClose} />
  if (!profile.data.name) return <OwnProfileForm profile={profile.data} submitLabel="Weiter" onCancel={onClose} onSaved={saved => client.setQueryData(connectionKeys.profile, saved)} />
  return <>{children(profile.data)}</>
}

function Unavailable({ profile, onClose }: { profile: OwnProfile; onClose: () => void }) {
  const client = useQueryClient()
  const [sure, setSure] = useState(false)
  const reset = useMutation({ mutationFn: federationConnections.resetProfile, onSuccess: () => client.invalidateQueries({ queryKey: ['federation'] }) })
  return (
    <div className="module-ui">
      <div className="module-alert" role="alert">{profile.problem}</div>
      {profile.can_reset && (
        <>
          <p>Ist der alte Wert verloren, hilft nur ein Neuanfang: Dieses CrateDesk bekommt einen neuen Schlüssel, alle bestehenden Verbindungen enden und müssen neu eingeladen werden. Kontakte und Zumietungen bleiben erhalten.</p>
          <div className="partner-choices"><label><input type="checkbox" checked={sure} onChange={event => setSure(event.target.checked)} /><span>Ja, alle Verbindungen beenden und neu anfangen</span></label></div>
          {reset.error && <div className="module-alert" role="alert">{wireError(reset.error)}</div>}
        </>
      )}
      <div className="module-actions">
        <button type="button" className="btn btn--secondary" onClick={onClose}>Schließen</button>
        {profile.can_reset && <button type="button" className="btn btn--danger" disabled={!sure || reset.isPending} onClick={() => reset.mutate()}>Neu anfangen</button>}
      </div>
    </div>
  )
}
