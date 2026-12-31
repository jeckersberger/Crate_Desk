import type { ReactNode } from 'react'
import { Link, useLocation } from 'react-router-dom'
import { COUNTRIES } from '../../config/countries'
import { usePublicCompany, type PublicCompany } from '../../services/publicCompany'
import './Legal.scss'

/** Name, address and contact as stored in the company settings. */
export function CompanyAddress({ company, contact = false }: { company: PublicCompany; contact?: boolean }) {
  const country = COUNTRIES.find(([code]) => code === company.country)?.[1] ?? company.country
  const lines = [company.name, company.street, `${company.zip} ${company.city}`.trim(), country].filter(Boolean)
  return <>
    <address className="legal-address">{lines.map(line => <span key={line}>{line}</span>)}</address>
    {contact && <address className="legal-address">
      {company.phone && <span>Telefon: {company.phone}</span>}
      {company.email && <span>E-Mail: <a href={`mailto:${company.email}`}>{company.email}</a></span>}
    </address>}
  </>
}

/** Own text of the company; blank lines separate paragraphs. */
export function OwnText({ text }: { text: string }) {
  return <>{text.split(/\n\s*\n/).filter(part => part.trim()).map((part, index) => <p key={index} className="legal-text">{part.trim()}</p>)}</>
}

export function LegalSection({ title, children }: { title: string; children: ReactNode }) {
  return <section className="legal-section"><h2>{title}</h2>{children}</section>
}

/** Frame of the public pages: every company shows its own details. */
export default function LegalPage({ title, other, children }: { title: string; other: { to: string; label: string }; children: (company: PublicCompany) => ReactNode }) {
  const company = usePublicCompany(), { search } = useLocation()
  // Aus dem Webshop geöffnet führt der Weg dorthin zurück; Kunden haben keine Anmeldung.
  const shop = new URLSearchParams(search).has('shop')
  return (
    <div className="legal-page">
      <div className="legal-card">
        <div className="legal-card__header">
          <Link to={shop ? '/shop' : '/login'} className="legal-card__back">{shop ? 'Zurück zum Shop' : 'Zurück zur Anmeldung'}</Link>
          <h1 className="legal-card__title">{title}</h1>
        </div>
        <div className="legal-card__content">
          {company.isLoading && <p>Angaben werden geladen…</p>}
          {company.isError && <p role="alert">Die Angaben konnten nicht geladen werden. <button type="button" onClick={() => void company.refetch()}>Erneut versuchen</button></p>}
          {company.isSuccess && !company.data && <p>Die Firmendaten sind noch nicht hinterlegt.</p>}
          {company.data && children(company.data)}
        </div>
        <div className="legal-card__footer"><Link to={shop ? `${other.to}?shop` : other.to} className="legal-card__link">{other.label}</Link></div>
      </div>
    </div>
  )
}
