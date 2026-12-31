import { FormEvent, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle, Check, Copy, ShieldCheck, ShieldOff, UserPlus, Users, X } from 'lucide-react'
import EmptyState from '../../../components/EmptyState/EmptyState'
import { PersonalDataDialog } from '../../../components/PersonalData/PersonalDataDialog'
import { SkeletonTable } from '../../../components/Skeleton/SkeletonLoader'
import { useAuthStore } from '../../../stores/authStore'
import { apiErrorMessage } from '../../../services/apiError'
import { userApi, type InviteUserInput, type InviteUserResult, type ManagedUser, type UserRole } from '../../../services/auth'
import { usePermissions } from '../../../services/roles'
import { twoFactorApi } from '../../../services/twoFactor'
import { TwoFactorPolicyCard, TwoFactorResetDialog } from './TwoFactorAdmin'
import '../Settings.scss'

const ROLES: Array<{ value: UserRole; label: string; description: string }> = [
  { value: 'admin', label: 'Administrator', description: 'Vollzugriff auf Benutzer, Einstellungen und alle Arbeitsbereiche' },
  { value: 'manager', label: 'Manager', description: 'Plant Projekte und verwaltet operative Daten' },
  { value: 'user', label: 'Mitarbeiter', description: 'Scannt, erfasst Kontakte, Dokumente und Ausgaben' },
  { value: 'viewer', label: 'Nur Ansicht', description: 'Kann Daten ansehen, aber nicht verändern' },
]

const initialInvite: InviteUserInput = { first_name: '', last_name: '', email: '', role: 'user' }
const modalOverlayStyle = {
  position: 'fixed' as const,
  inset: 0,
  zIndex: 1050,
  display: 'flex',
  alignItems: 'center',
  justifyContent: 'center',
  padding: 'var(--spacing-4)',
  background: 'rgba(0, 0, 0, 0.62)',
}

function UsersPage() {
  const queryClient = useQueryClient()
  const currentUserId = useAuthStore(state => state.user?.id)
  const { admin } = usePermissions()
  const [showInvite, setShowInvite] = useState(false)
  const [invite, setInvite] = useState<InviteUserInput>(initialInvite)
  const [inviteResult, setInviteResult] = useState<InviteUserResult | null>(null)
  const [copied, setCopied] = useState(false)
  const [lockConfirm, setLockConfirm] = useState<ManagedUser | null>(null)

  const [privacyUser, setPrivacyUser] = useState<ManagedUser | null>(null)
  const [resetUser, setResetUser] = useState<ManagedUser | null>(null)

  const usersQuery = useQuery({ queryKey: ['users'], queryFn: userApi.list })
  const twoFactorUsers = useQuery({ queryKey: ['two-factor-users'], queryFn: twoFactorApi.users, enabled: admin })

  const inviteMutation = useMutation({
    mutationFn: userApi.invite,
    onSuccess: result => {
      setInviteResult(result)
      setInvite(initialInvite)
      queryClient.invalidateQueries({ queryKey: ['users'] })
    },
  })

  const deactivateMutation = useMutation({
    mutationFn: userApi.deactivate,
    onSuccess: () => {
      setLockConfirm(null)
      queryClient.invalidateQueries({ queryKey: ['users'] })
    },
  })

  const activateMutation = useMutation({
    mutationFn: userApi.activate,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['users'] }),
  })

  const roleMutation = useMutation({
    mutationFn: ({ id, role }: { id: string; role: UserRole }) => userApi.updateRole(id, role),
    onSettled: () => queryClient.invalidateQueries({ queryKey: ['users'] }),
  })

  const closeInvite = () => {
    setShowInvite(false)
    setInvite(initialInvite)
    setInviteResult(null)
    setCopied(false)
    inviteMutation.reset()
  }

  const submitInvite = (event: FormEvent) => {
    event.preventDefault()
    inviteMutation.mutate({
      first_name: invite.first_name.trim(),
      last_name: invite.last_name.trim(),
      email: invite.email.trim(),
      role: invite.role,
    })
  }

  const copyPassword = async () => {
    if (!inviteResult) return
    await navigator.clipboard.writeText(inviteResult.temp_password)
    setCopied(true)
  }

  const roleLabel = (role: UserRole) => ROLES.find(item => item.value === role)?.label ?? role
  // Entfernte Personen stehen am Ende, sie sind nur noch Verlauf.
  const users = [...usersQuery.data ?? []].sort((a, b) => Number(!!a.anonymized_at) - Number(!!b.anonymized_at))

  return (
    <div className="sp-page">
      <div className="sp-header">
        <h1>Benutzer &amp; Team</h1>
        <p>Konten anlegen, Zugriffsrollen vergeben und den Zugang sperren.</p>
      </div>

      {admin ? (
        <div style={{ marginBottom: 'var(--spacing-4)' }}>
          <button className="sp-btn sp-btn--primary" onClick={() => setShowInvite(true)}>
            <UserPlus size={16} /> Benutzer anlegen
          </button>
        </div>
      ) : <p>Nur Administratoren können Konten anlegen, sperren und Rollen ändern.</p>}

      {usersQuery.isError && (
        <div className="sp-card" style={{ color: 'var(--color-danger-text)', marginBottom: 'var(--spacing-4)' }} role="alert">
          {apiErrorMessage(usersQuery.error, 'Die Benutzer konnten nicht geladen werden.')}
        </div>
      )}

      <div className="sp-card" style={{ padding: 0, overflowX: 'auto' }}>
        {usersQuery.isLoading ? (
          <SkeletonTable rows={4} columns={5} />
        ) : users.length === 0 && !usersQuery.isError ? (
          <EmptyState icon={Users} title="Noch keine Teammitglieder" description="Legen Sie ein Konto für das erste Teammitglied an." action={admin ? { label: 'Benutzer anlegen', onClick: () => setShowInvite(true) } : undefined} compact />
        ) : (
          <table className="sp-table">
            <thead><tr><th>Name</th><th>E-Mail</th><th>Rolle</th><th>Status</th><th>Aktion</th></tr></thead>
            <tbody>
              {users.map(user => {
                const isCurrent = user.id === currentUserId
                const twoStep = twoFactorUsers.data?.includes(user.id) === true
                return (
                  <tr key={user.id} className={user.is_active ? undefined : 'is-inactive'}>
                    <td style={{ fontWeight: 'var(--font-weight-medium)' }}>{user.first_name} {user.last_name}</td>
                    <td>{user.anonymized_at ? '—' : user.email}</td>
                    <td>
                      {admin && !isCurrent && user.is_active ? (
                        <select className="sp-select" aria-label={`Rolle von ${user.first_name} ${user.last_name}`} value={user.role} disabled={roleMutation.isPending} onChange={event => roleMutation.mutate({ id: user.id, role: event.target.value as UserRole })}>
                          {ROLES.map(role => <option key={role.value} value={role.value}>{role.label}</option>)}
                        </select>
                      ) : <span className={user.role === 'admin' ? 'badge badge--primary' : user.role === 'manager' ? 'badge badge--success' : 'badge badge--secondary'}>{roleLabel(user.role)}</span>}
                    </td>
                    <td><span className={user.is_active ? 'badge badge--success' : 'badge badge--danger'}>{user.is_active ? (user.last_login ? 'Aktiv' : 'Noch nicht angemeldet') : user.anonymized_at ? 'Personendaten entfernt' : 'Gesperrt'}</span>{twoStep && <span className="badge badge--primary" style={{ marginLeft: 'var(--spacing-2)' }}>Zwei Schritte</span>}</td>
                    <td><div className="sp-table__actions">
                      {admin && twoStep && !isCurrent && <button className="sp-btn sp-btn--secondary" onClick={() => setResetUser(user)} title="Hilft, wenn das Handy verloren ist">Zweiten Schritt zurücksetzen</button>}
                      {admin && !user.anonymized_at && <button className="sp-btn sp-btn--secondary" onClick={() => setPrivacyUser(user)} title="Auskunft und Entfernen der Personendaten">Datenschutz</button>}
                      {isCurrent ? (
                        <span style={{ color: 'var(--color-text-muted)', fontSize: 'var(--font-size-xs)' }}>Eigenes Konto</span>
                      ) : !admin || user.anonymized_at ? null : user.is_active ? (
                        <button className="sp-btn sp-btn--secondary" onClick={() => setLockConfirm(user)}><ShieldOff size={14} /> Sperren</button>
                      ) : (
                        <button className="sp-btn sp-btn--secondary" onClick={() => activateMutation.mutate(user.id)} disabled={activateMutation.isPending}><ShieldCheck size={14} /> Entsperren</button>
                      )}
                    </div></td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        )}
      </div>

      {roleMutation.isError && <p style={{ color: 'var(--color-danger-text)' }} role="alert">{apiErrorMessage(roleMutation.error, 'Die Rolle konnte nicht geändert werden.')}</p>}
      {roleMutation.isSuccess && <p role="status">Rolle geändert. Die Person muss sich neu anmelden.</p>}
      {activateMutation.isError && <p style={{ color: 'var(--color-danger-text)' }} role="alert">{apiErrorMessage(activateMutation.error, 'Der Benutzer konnte nicht entsperrt werden.')}</p>}

      {twoFactorUsers.isError && <p style={{ color: 'var(--color-danger-text)' }} role="alert">{apiErrorMessage(twoFactorUsers.error, 'Es ist nicht bekannt, wer die Anmeldung in zwei Schritten nutzt.')}</p>}
      {admin && <TwoFactorPolicyCard />}
      {privacyUser && (
        <PersonalDataDialog
          target={{ kind: 'user', id: privacyUser.id, name: `${privacyUser.first_name} ${privacyUser.last_name}`.trim() || privacyUser.email }}
          blocked={privacyUser.id === currentUserId ? 'Das eigene Konto lässt sich nicht entfernen. Das kann nur ein anderer Administrator.' : privacyUser.is_active ? 'Erst möglich, wenn die Person ausgeschieden ist: Bitte zuerst den Zugang sperren.' : undefined}
          onClose={() => setPrivacyUser(null)}
        />
      )}
      {resetUser && <TwoFactorResetDialog user={resetUser} onClose={() => setResetUser(null)} />}

      {lockConfirm && (
        <div style={modalOverlayStyle} onClick={() => setLockConfirm(null)}>
          <div className="sp-card" style={{ width: 440, maxWidth: '100%', margin: 0 }} onClick={event => event.stopPropagation()}>
            <AlertTriangle size={36} style={{ color: 'var(--color-warning-text)', marginBottom: 'var(--spacing-3)' }} />
            <h2 style={{ marginTop: 0 }}>Zugang sperren?</h2>
            <p><strong>{lockConfirm.first_name} {lockConfirm.last_name}</strong> kann sich danach nicht mehr anmelden. Das Konto und seine Zuordnungen bleiben erhalten.</p>
            {deactivateMutation.isError && <p style={{ color: 'var(--color-danger-text)' }} role="alert">{apiErrorMessage(deactivateMutation.error, 'Der Zugang konnte nicht gesperrt werden.')}</p>}
            <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 'var(--spacing-3)', marginTop: 'var(--spacing-5)' }}>
              <button className="sp-btn sp-btn--secondary" onClick={() => setLockConfirm(null)}>Abbrechen</button>
              <button className="sp-btn sp-btn--primary" onClick={() => deactivateMutation.mutate(lockConfirm.id)} disabled={deactivateMutation.isPending}>{deactivateMutation.isPending ? 'Wird gesperrt…' : 'Zugang sperren'}</button>
            </div>
          </div>
        </div>
      )}

      {showInvite && (
        <div style={modalOverlayStyle} onClick={closeInvite}>
          <div className="sp-card" style={{ width: 520, maxWidth: '100%', margin: 0 }} onClick={event => event.stopPropagation()}>
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 'var(--spacing-4)' }}>
              <h2 style={{ margin: 0 }}>{inviteResult ? 'Konto angelegt' : 'Benutzer anlegen'}</h2>
              <button className="sp-btn sp-btn--secondary" onClick={closeInvite} aria-label="Dialog schließen"><X size={18} /></button>
            </div>

            {inviteResult ? (
              <div>
                <p><strong>{inviteResult.user.first_name} {inviteResult.user.last_name}</strong> kann sich mit {inviteResult.user.email} anmelden.</p>
                <div className="sp-field">
                  <label className="sp-label" htmlFor="temporary-password">Startpasswort</label>
                  <div style={{ display: 'flex', gap: 'var(--spacing-2)' }}>
                    <input id="temporary-password" className="sp-input" value={inviteResult.temp_password} readOnly style={{ flex: 1, fontFamily: 'monospace' }} />
                    <button className="sp-btn sp-btn--secondary" onClick={copyPassword}>{copied ? <Check size={16} /> : <Copy size={16} />} {copied ? 'Kopiert' : 'Kopieren'}</button>
                  </div>
                </div>
                <p style={{ color: 'var(--color-text-muted)', fontSize: 'var(--font-size-sm)' }}>Das Passwort wird nur hier angezeigt. Übermitteln Sie es über einen sicheren Kanal. Es wurde keine E-Mail versendet.</p>
                <div style={{ display: 'flex', justifyContent: 'flex-end', marginTop: 'var(--spacing-5)' }}><button className="sp-btn sp-btn--primary" onClick={closeInvite}>Fertig</button></div>
              </div>
            ) : (
              <form onSubmit={submitInvite}>
                <p style={{ color: 'var(--color-text-secondary)' }}>Der Server erzeugt ein Startpasswort, das nach dem Anlegen einmalig angezeigt wird.</p>
                <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 'var(--spacing-3)' }}>
                  <div className="sp-field"><label className="sp-label" htmlFor="invite-first-name">Vorname *</label><input id="invite-first-name" className="sp-input" value={invite.first_name} onChange={event => setInvite({ ...invite, first_name: event.target.value })} required autoFocus /></div>
                  <div className="sp-field"><label className="sp-label" htmlFor="invite-last-name">Nachname *</label><input id="invite-last-name" className="sp-input" value={invite.last_name} onChange={event => setInvite({ ...invite, last_name: event.target.value })} required /></div>
                </div>
                <div className="sp-field"><label className="sp-label" htmlFor="invite-email">E-Mail-Adresse *</label><input id="invite-email" className="sp-input" type="email" value={invite.email} onChange={event => setInvite({ ...invite, email: event.target.value })} required /></div>
                <div className="sp-field">
                  <label className="sp-label" htmlFor="invite-role">Rolle</label>
                  <select id="invite-role" className="sp-input" value={invite.role} onChange={event => setInvite({ ...invite, role: event.target.value as UserRole })}>
                    {ROLES.map(role => <option key={role.value} value={role.value}>{role.label} – {role.description}</option>)}
                  </select>
                </div>
                {inviteMutation.isError && <p style={{ color: 'var(--color-danger-text)' }} role="alert">{apiErrorMessage(inviteMutation.error, 'Das Konto konnte nicht angelegt werden.')}</p>}
                <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 'var(--spacing-3)', marginTop: 'var(--spacing-5)' }}>
                  <button type="button" className="sp-btn sp-btn--secondary" onClick={closeInvite}>Abbrechen</button>
                  <button type="submit" className="sp-btn sp-btn--primary" disabled={inviteMutation.isPending}>{inviteMutation.isPending ? 'Wird angelegt…' : 'Konto anlegen'}</button>
                </div>
              </form>
            )}
          </div>
        </div>
      )}
    </div>
  )
}

export default UsersPage
