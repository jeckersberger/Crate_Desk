import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Laptop, LogOut, Monitor, Smartphone } from 'lucide-react'
import { QRLoginModal } from '../../components/QRLoginModal/QRLoginModal'
import { apiErrorMessage } from '../../services/apiError'
import { authApi } from '../../services/auth'
import { usePermissions } from '../../services/roles'
import { describeUserAgent } from './userAgent'

const formatTime = (value: string) => new Date(value).toLocaleString('de-DE', { dateStyle: 'medium', timeStyle: 'short' })

export default function SessionsCard() {
  const queryClient = useQueryClient()
  const { write } = usePermissions()
  const [scannerOpen, setScannerOpen] = useState(false)
  const sessions = useQuery({ queryKey: ['sessions'], queryFn: authApi.sessions })
  const refresh = () => queryClient.invalidateQueries({ queryKey: ['sessions'] })
  const revoke = useMutation({ mutationFn: authApi.revokeSession, onSuccess: refresh })
  const revokeOthers = useMutation({ mutationFn: authApi.revokeOtherSessions, onSuccess: refresh })
  const list = sessions.data ?? []
  const failed = revoke.error ?? revokeOthers.error

  return (
    <div className="profile__card">
      <div className="profile__cardHeader"><Monitor size={20} /><h2>Aktive Sitzungen</h2></div>
      {sessions.isLoading && <p className="profile__hint">Sitzungen werden geladen…</p>}
      {sessions.isError && <p className="profile__error" role="alert">{apiErrorMessage(sessions.error, 'Die Sitzungen konnten nicht geladen werden.')} <button type="button" className="profile__link" onClick={() => void sessions.refetch()}>Erneut laden</button></p>}
      <div className="profile__sessionList">
        {list.map(session => (
          <div key={session.id} className={`profile__sessionItem ${session.current ? 'profile__sessionItem--current' : ''}`}>
            <div className="profile__sessionIcon"><Laptop size={18} /></div>
            <div className="profile__sessionInfo">
              <span className="profile__sessionBrowser">{describeUserAgent(session.user_agent)}{session.current && <span className="profile__sessionCurrent">Aktuelle Sitzung</span>}</span>
              <span className="profile__sessionMeta">Zuletzt aktiv: {formatTime(session.last_activity)}{session.ip_address && <> · {session.ip_address}</>}</span>
            </div>
            {!session.current && <button type="button" className="profile__link" disabled={revoke.isPending} onClick={() => revoke.mutate(session.id)}>Beenden</button>}
          </div>
        ))}
      </div>
      {failed && <p className="profile__error" role="alert">{apiErrorMessage(failed, 'Die Sitzung konnte nicht beendet werden.')}</p>}
      {revokeOthers.isSuccess && <p className="profile__hint" role="status">{revokeOthers.data === 1 ? 'Eine andere Sitzung wurde beendet.' : `${revokeOthers.data} andere Sitzungen wurden beendet.`}</p>}
      <p className="profile__hint">Ein beendetes Gerät verliert den Zugriff spätestens nach 15 Minuten.</p>
      <button type="button" className="profile__btn profile__btn--danger" onClick={() => revokeOthers.mutate()} disabled={revokeOthers.isPending || !list.some(session => !session.current)}>
        <LogOut size={16} />{revokeOthers.isPending ? 'Wird beendet…' : 'Alle anderen Sitzungen beenden'}
      </button>
      {write && <button type="button" className="profile__btn" onClick={() => setScannerOpen(true)}><Smartphone size={16} />Scanner per QR-Code anmelden</button>}
      <QRLoginModal isOpen={scannerOpen} onClose={() => { setScannerOpen(false); void refresh() }} />
    </div>
  )
}
