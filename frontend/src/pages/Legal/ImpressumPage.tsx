import LegalPage, { CompanyAddress, LegalSection, OwnText } from './LegalPage'

export default function ImpressumPage() {
  return (
    <LegalPage title="Impressum" other={{ to: '/datenschutz', label: 'Datenschutzerklärung' }}>
      {company => <>
        <LegalSection title="Angaben gemäß § 5 DDG"><CompanyAddress company={company} /></LegalSection>
        {company.managing_director && <LegalSection title="Vertreten durch"><p>{company.managing_director}</p></LegalSection>}
        {(company.phone || company.email) && <LegalSection title="Kontakt">
          <address className="legal-address">
            {company.phone && <span>Telefon: {company.phone}</span>}
            {company.email && <span>E-Mail: <a href={`mailto:${company.email}`}>{company.email}</a></span>}
          </address>
        </LegalSection>}
        {company.trade_register && <LegalSection title="Handelsregister"><p>{company.trade_register}</p></LegalSection>}
        {company.vat_id && <LegalSection title="Umsatzsteuer-Identifikationsnummer gemäß § 27a UStG"><p>{company.vat_id}</p></LegalSection>}
        {company.imprint_extra && <LegalSection title="Weitere Angaben"><OwnText text={company.imprint_extra} /></LegalSection>}
      </>}
    </LegalPage>
  )
}
