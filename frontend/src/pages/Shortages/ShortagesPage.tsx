import { useState } from 'react'
import { canManageStock } from '../../services/equipmentStock'
import { useAuthStore } from '../../stores/authStore'
import { SubRentalForm } from '../Federation/SubRentalForm'
import { LoansPanel } from '../Federation/loans/LoansPanel'
import { PartnerSearch, type PartnerSearchPreset } from '../Federation/loans/PartnerSearch'
import { ShortageTable, type SubRentalPreset } from './ShortageTable'
import '../../styles/modulePage.scss'

const tabs = [{ key: 'shortages', label: 'Engpässe' }, { key: 'subrentals', label: 'Zumietungen' }] as const

function ShortagesPage() {
  const [active, setActive] = useState<(typeof tabs)[number]['key']>('shortages')
  const [subRental, setSubRental] = useState<{ preset?: SubRentalPreset } | null>(null)
  const [asking, setAsking] = useState<PartnerSearchPreset | null>(null)
  const canSubRent = canManageStock(useAuthStore(state => state.token))
  return (
    <div className="module-ui">
      <div className="module-head">
        <div>
          <h1>Engpässe</h1>
          <p className="module-hint">Geräte, deren Bedarf den vermietbaren Bestand übersteigt.</p>
        </div>
        {canSubRent && active === 'shortages' && <button type="button" className="btn btn--primary" onClick={() => setSubRental({})}>Zumietung anlegen</button>}
      </div>
      <div className="module-tabs" role="tablist" aria-label="Engpässe und Zumietungen">
        {tabs.map(tab => <button key={tab.key} type="button" role="tab" aria-selected={active === tab.key} onClick={() => setActive(tab.key)}>{tab.label}</button>)}
      </div>
      {active === 'subrentals' ? <LoansPanel role="borrower" /> : <ShortageTable onSubRent={canSubRent ? preset => setSubRental({ preset }) : undefined} onAsk={canSubRent ? setAsking : undefined} />}
      {subRental && <SubRentalForm preset={subRental.preset} onClose={() => setSubRental(null)} onSaved={() => { setSubRental(null); setActive('subrentals') }} />}
      {asking && <PartnerSearch preset={asking} onClose={() => setAsking(null)} />}
    </div>
  )
}

export default ShortagesPage
