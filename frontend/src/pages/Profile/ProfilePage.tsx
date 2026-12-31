import { Link } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { Bell, Calendar, Globe, Moon, Shield, Sun } from 'lucide-react'
import { apiErrorMessage } from '../../services/apiError'
import { authApi, displayName } from '../../services/auth'
import { ROLE_LABELS, usePermissions } from '../../services/roles'
import { useThemeStore } from '../../stores/themeStore'
import PasswordCard from './PasswordCard'
import ProfileDataCard from './ProfileDataCard'
import SessionsCard from './SessionsCard'
import TwoFactorCard from './TwoFactorCard'
import { dateWords } from '../../i18n/runtime'
import './Profile.scss'

function AppearanceCard() {
  const { isDarkMode, toggleDarkMode } = useThemeStore()
  const { write } = usePermissions()
  return (
    <div className="profile__card">
      <div className="profile__cardHeader"><Globe size={20} /><h2>Darstellung</h2></div>
      <div className="profile__form">
        <div className="profile__formGroup">
          <span className="profile__label">Design auf diesem Gerät</span>
          <div className="profile__themeSwitch">
            <button type="button" aria-pressed={isDarkMode} className={`profile__themeOption ${isDarkMode ? 'profile__themeOption--active' : ''}`} onClick={() => { if (!isDarkMode) toggleDarkMode() }}><Moon size={16} />Dunkel</button>
            <button type="button" aria-pressed={!isDarkMode} className={`profile__themeOption ${!isDarkMode ? 'profile__themeOption--active' : ''}`} onClick={() => { if (isDarkMode) toggleDarkMode() }}><Sun size={16} />Hell</button>
          </div>
        </div>
        <Link to="/settings/locale" className="profile__link">Sprache ändern</Link>
        {write && <Link to="/settings/notifications" className="profile__link"><Bell size={14} /> Benachrichtigungen einstellen</Link>}
      </div>
    </div>
  )
}

export default function ProfilePage() {
  const profile = useQuery({ queryKey: ['profile'], queryFn: authApi.me })
  const account = profile.data
  if (profile.isLoading) return <div className="profile"><p>Profil wird geladen…</p></div>
  if (!account) {
    return (
      <div className="profile">
        <p className="profile__error" role="alert">{apiErrorMessage(profile.error, 'Das Profil konnte nicht geladen werden.')}</p>
        <button type="button" className="profile__btn" onClick={() => void profile.refetch()}>Erneut laden</button>
      </div>
    )
  }
  const name = displayName(account)
  const initials = name.split(' ').map(part => part[0]).join('').toUpperCase().slice(0, 2)
  return (
    <div className="profile">
      <div className="profile__header">
        <div className="profile__avatarSection">
          <div className="profile__avatarRing"><div className="profile__avatar">{initials}</div></div>
          <div className="profile__headerInfo">
            <h1 className="profile__name">{name}</h1>
            <p className="profile__email">{account.email}</p>
            <div className="profile__badges">
              <span className="profile__roleBadge"><Shield size={12} />{ROLE_LABELS[account.role]}</span>
              <span className="profile__dateBadge"><Calendar size={12} />Konto seit {new Date(account.created_at).toLocaleDateString(dateWords(), { month: 'long', year: 'numeric' })}</span>
            </div>
          </div>
        </div>
      </div>
      <div className="profile__grid">
        <ProfileDataCard key={account.id} account={account} />
        <PasswordCard />
        <TwoFactorCard />
        <SessionsCard />
        <AppearanceCard />
      </div>
    </div>
  )
}
