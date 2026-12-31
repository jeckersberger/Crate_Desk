import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import ErrorState from '../../../components/ErrorState/ErrorState'
import { SkeletonCard } from '../../../components/Skeleton/SkeletonLoader'
import { wireError } from '../../../services/moduleWire'
import { NOTIFICATION_EVENTS, notificationPreferencesApi, type CompanyPreference, type NotificationChannel, type NotificationEvent, type NotificationPreference } from '../../../services/notificationPreferences'
import { usePermissions } from '../../../services/roles'
import '../Settings.scss'

const GROUPS = { office: 'Angebote und Rechnungen', warehouse: 'Lager und Werkstatt', own: 'Deine Einsätze und Aufgaben', mail: 'E-Mail' } as const
const CHANNELS: Record<NotificationChannel, string> = { in_app: 'In CrateDesk', email: 'E-Mail' }
const queryKey = ['notification-preferences'], companyKey = ['notification-preferences', 'company']
const small = { fontSize: 'var(--font-size-sm)' }

const isSame = (a: NotificationPreference, b: Pick<NotificationPreference, 'type' | 'channel'>) => a.type === b.type && a.channel === b.channel

interface ToggleProps { label: string; name: string; hint: string; checked: boolean; disabled: boolean; onChange: (enabled: boolean) => void }

function Toggle({ label, name, hint, checked, disabled, onChange }: ToggleProps) {
  return (
    <label className="sp-toggle" style={{ marginBottom: 'var(--spacing-2)', gap: 'var(--spacing-4)' }}>
      <span className="sp-toggle__label"><strong>{label}</strong>{hint && <span>{hint}</span>}</span>
      <input type="checkbox" aria-label={name} checked={checked} disabled={disabled} onChange={event => onChange(event.target.checked)} />
    </label>
  )
}

/** Eigene Einstellungen, nach Bereichen. Wer einen Anlass nie gemeldet bekommt, sieht ihn nicht. */
function OwnPreferences({ data }: { data: NotificationPreference[] }) {
  const client = useQueryClient()
  const change = useMutation({
    mutationFn: notificationPreferencesApi.update,
    onSuccess: saved => {
      client.setQueryData<NotificationPreference[]>(queryKey, current => current?.map(item => isSame(item, saved) ? { ...item, enabled: saved.enabled } : item))
      void client.invalidateQueries({ queryKey, exact: true })
    },
  })
  const events = Object.keys(NOTIFICATION_EVENTS) as NotificationEvent[]
  return (
    <>
      {(Object.keys(GROUPS) as (keyof typeof GROUPS)[]).map(group => {
        const items = events.filter(type => NOTIFICATION_EVENTS[type].group === group).flatMap(type => data.filter(item => item.type === type))
        if (items.length === 0) return null
        return (
          <section key={group} className="sp-card" aria-labelledby={`events-${group}`}>
            <h2 className="sp-card__title" id={`events-${group}`}>{GROUPS[group]}</h2>
            {items.map(item => {
              const { label, description } = NOTIFICATION_EVENTS[item.type]
              const several = items.filter(other => other.type === item.type).length > 1
              const recipient = item.channel === 'email' && item.enabled && item.recipient_email ? ` an ${item.recipient_email}` : ''
              return <Toggle key={item.type + item.channel} label={several ? `${label} (${CHANNELS[item.channel]}${recipient})` : label} name={several ? `${label}: ${CHANNELS[item.channel]}` : label}
                hint={item.company_off ? 'Für die ganze Firma abgeschaltet.' : description} checked={item.enabled && !item.company_off} disabled={change.isPending || item.company_off}
                onChange={enabled => change.mutate({ type: item.type, channel: item.channel, enabled })} />
            })}
          </section>
        )
      })}
      {change.error && <p role="alert" style={{ color: 'var(--color-danger-text)', ...small }}>Nicht gespeichert: {wireError(change.error)}</p>}
      {data.some(item => item.channel === 'email' && item.enabled) && <p style={{ color: 'var(--color-text-muted)', ...small }}>E-Mail-Benachrichtigungen werden über den in den E-Mail-Einstellungen hinterlegten Mailserver verschickt.</p>}
    </>
  )
}

/** Schalter für alle Benutzer der Firma. */
function CompanyPreferences() {
  const client = useQueryClient()
  const { data, error, refetch } = useQuery({ queryKey: companyKey, queryFn: notificationPreferencesApi.company })
  const change = useMutation({
    mutationFn: notificationPreferencesApi.updateCompany,
    onSuccess: saved => {
      client.setQueryData<CompanyPreference[]>(companyKey, current => current?.map(item => item.type === saved.type ? saved : item))
      void client.invalidateQueries({ queryKey })
    },
  })
  if (error && !data) return <ErrorState compact title="Einstellungen der Firma konnten nicht geladen werden" description={wireError(error)} onRetry={() => void refetch()} />
  if (!data) return null
  return (
    <section className="sp-card" aria-labelledby="events-company">
      <h2 className="sp-card__title" id="events-company">Für die ganze Firma</h2>
      <p style={{ margin: '0 0 var(--spacing-4)', color: 'var(--color-text-secondary)', ...small }}>Was hier aus ist, bekommt niemand, egal was die einzelnen Benutzer eingestellt haben.</p>
      {data.map(item => <Toggle key={item.type} label={NOTIFICATION_EVENTS[item.type].label} name={`Ganze Firma: ${NOTIFICATION_EVENTS[item.type].label}`} hint=""
        checked={item.enabled} disabled={change.isPending} onChange={enabled => change.mutate({ type: item.type, enabled })} />)}
      {change.error && <p role="alert" style={{ color: 'var(--color-danger-text)', ...small }}>Nicht gespeichert: {wireError(change.error)}</p>}
    </section>
  )
}

function NotificationSettingsPage() {
  const { manage } = usePermissions()
  const { data, error, isPending, refetch } = useQuery({ queryKey, queryFn: notificationPreferencesApi.list })
  return (
    <div className="sp-page">
      <div className="sp-header">
        <h1>Benachrichtigungen</h1>
        <p>Lege fest, worüber CrateDesk dich persönlich informiert. Änderungen werden sofort gespeichert.</p>
      </div>
      {isPending && <SkeletonCard count={3} />}
      {error && !data && <ErrorState title="Einstellungen konnten nicht geladen werden" description={wireError(error)} onRetry={() => void refetch()} />}
      {data && <OwnPreferences data={data} />}
      {data && manage && <CompanyPreferences />}
    </div>
  )
}

export default NotificationSettingsPage
