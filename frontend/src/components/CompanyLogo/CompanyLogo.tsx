import { useQuery } from '@tanstack/react-query'
import { useBlobUrl } from '../../hooks/useBlobUrl'
import { companyLogo, logoKey } from '../../services/companyLogo'
import { useAuthStore } from '../../stores/authStore'
import './CompanyLogo.scss'

/** Logo der angemeldeten Firma; leer, solange keines hinterlegt ist. */
export function useCompanyLogo() {
  const tenant = useAuthStore(state => state.tenantId)
  const logo = useQuery({ queryKey: [...logoKey, tenant], queryFn: companyLogo.load, enabled: !!tenant, staleTime: 30 * 60_000, retry: false })
  return { ...logo, url: useBlobUrl(logo.data) }
}

/** Firmenlogo der Anmeldeseite oder das übliche Zeichen. */
export function LoginLogo({ children }: { children: JSX.Element }) {
  const logo = useQuery({ queryKey: ['public-logo'], queryFn: companyLogo.loadPublic, staleTime: 5 * 60_000, retry: false })
  const url = useBlobUrl(logo.data)
  return url ? <img className="company-logo company-logo--login" src={url} alt="Firmenlogo" /> : children
}

/** Kopf der Navigation: Firmenlogo, sonst das Zeichen von CrateDesk. */
export function NavigationLogo({ compact }: { compact: boolean }) {
  const { url } = useCompanyLogo()
  if (url) return <img className={`company-logo company-logo--${compact ? 'compact' : 'navigation'}`} src={url} alt="Firmenlogo" title="CrateDesk" />
  return <><div className="sidebar__logo-icon">CD</div>{!compact && <span className="sidebar__logo-text">CrateDesk</span>}</>
}
