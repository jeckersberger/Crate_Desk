import { useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import EmptyState from '../../components/EmptyState/EmptyState'
import { Select } from '../../components/Form/Select'
import { formatDateTime, wireError } from '../../services/moduleWire'
import { notificationApi, notificationTarget } from '../../services/notification'
import { toast } from '../../utils/toasts'
import { Loaded, Pager } from '../Invoices/financeViews'

const PER_PAGE = 25

export default function NotificationsPage() {
  const client = useQueryClient()
  const [page, setPage] = useState(1)
  const [unreadOnly, setUnreadOnly] = useState(false)
  const entries = useQuery({ queryKey: ['notifications', 'page', unreadOnly, page], queryFn: () => notificationApi.page(page, PER_PAGE, unreadOnly), placeholderData: keepPreviousData })
  const options = {
    onSuccess: () => { setPage(1); return client.invalidateQueries({ queryKey: ['notifications'] }) },
    onError: (error: unknown) => { toast.error('Nicht als gelesen markiert', wireError(error)) },
  }
  const markOne = useMutation({ mutationFn: notificationApi.markRead, ...options, onSuccess: () => client.invalidateQueries({ queryKey: ['notifications'] }) })
  const markAll = useMutation({ mutationFn: notificationApi.markAllRead, ...options })

  return (
    <div className="module-ui finance-ui">
      <header className="module-head">
        <div><h1>Benachrichtigungen</h1><p className="module-hint">Hinweise, die CrateDesk für dich angelegt hat</p></div>
        <div className="module-actions">
          <Link className="btn btn--secondary" to="/settings/notifications">Einstellungen</Link>
          <button type="button" className="btn btn--primary" onClick={() => markAll.mutate()} disabled={markAll.isPending || !entries.data?.items.some(entry => !entry.is_read)}>Alle als gelesen markieren</button>
        </div>
      </header>
      <div className="module-filters">
        <Select id="notification-state" label="Anzeigen" options={[{ value: '', label: 'Alle' }, { value: 'unread', label: 'Nur ungelesene' }]} value={unreadOnly ? 'unread' : ''} onChange={event => { setUnreadOnly(event.target.value === 'unread'); setPage(1) }} />
      </div>
      <Loaded query={entries} failed="Benachrichtigungen konnten nicht geladen werden">
        {data => data.items.length === 0 ? <EmptyState compact title={unreadOnly ? 'Alles gelesen' : 'Keine Benachrichtigungen'} /> : (
          <>
            <div className="module-table-wrap">
              <table className="module-table">
                <thead><tr><th>Hinweis</th><th>Zeitpunkt</th><th>Aktionen</th></tr></thead>
                <tbody>
                  {data.items.map(entry => {
                    const target = notificationTarget(entry.reference_type, entry.reference_id)
                    return (
                      <tr key={entry.id}>
                        <td>{entry.is_read ? entry.title : <strong>{entry.title}</strong>}{entry.message && <small className="module-text">{entry.message}</small>}</td>
                        <td>{formatDateTime(entry.created_at)}</td>
                        <td>
                          <div className="module-actions">
                            {target && <Link className="btn btn--secondary btn--sm" to={target}>Öffnen</Link>}
                            {!entry.is_read && <button type="button" className="btn btn--secondary btn--sm" disabled={markOne.isPending} onClick={() => markOne.mutate(entry.id)}>Als gelesen markieren</button>}
                          </div>
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
            <Pager page={page} perPage={PER_PAGE} total={data.total} onChange={setPage} />
          </>
        )}
      </Loaded>
    </div>
  )
}
