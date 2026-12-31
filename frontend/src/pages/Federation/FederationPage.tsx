import { useSearchParams } from 'react-router-dom'
import { usePermissions } from '../../services/roles'
import { LoanDetail } from './loans/LoanDetail'
import { LoansPanel } from './loans/LoansPanel'
import { PartnersPanel } from './PartnersPanel'
import { SharingPanel } from './sharing/SharingPanel'
import '../../styles/modulePage.scss'

const tabs = { rentals: 'Zumietungen', lending: 'Verleih an Partner', sharing: 'Freigaben', partners: 'Partnerfirmen' }
type Tab = keyof typeof tabs

function FederationPage() {
  const { manage } = usePermissions()
  // Benachrichtigungen führen mit ?leihe=… direkt zum Vorgang.
  const [params, setParams] = useSearchParams(), loan = params.get('leihe')
  const visible = (Object.keys(tabs) as Tab[]).filter(key => key !== 'sharing' || manage)
  const tab = visible.find(key => key === params.get('bereich')) ?? 'rentals'
  return (
    <div className="module-ui">
      <div className="module-head">
        <div>
          <h1>Partnerfirmen und Zumietung</h1>
          <p className="module-hint">Material und Personal bei anderen Firmen anfragen, eigenes an Partner verleihen und alles bis zum Abschluss verfolgen.</p>
        </div>
      </div>
      <div className="module-tabs" role="tablist" aria-label="Bereich">
        {visible.map(key => (
          <button key={key} type="button" role="tab" aria-selected={tab === key} onClick={() => setParams({ bereich: key })}>{tabs[key]}</button>
        ))}
      </div>
      {tab === 'rentals' && <LoansPanel key="borrower" role="borrower" />}
      {tab === 'lending' && <LoansPanel key="lender" role="lender" />}
      {tab === 'sharing' && <SharingPanel />}
      {tab === 'partners' && <PartnersPanel />}
      {loan && <LoanDetail id={loan} onClose={() => setParams({ bereich: tab })} />}
    </div>
  )
}

export default FederationPage
