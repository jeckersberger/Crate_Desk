import { useState } from 'react'
import { DefinitionsPanel } from './DefinitionsPanel'
import { InstancesPanel } from './InstancesPanel'
import '../../styles/modulePage.scss'

const tabs = { instances: 'Gestartete Abläufe', definitions: 'Definitionen' }
type Tab = keyof typeof tabs

function WorkflowsPage() {
  const [tab, setTab] = useState<Tab>('instances')
  return (
    <div className="module-ui">
      <div className="module-head">
        <div>
          <h1>Abläufe</h1>
          <p className="module-hint">
            Wiederkehrende Arbeiten Schritt für Schritt abhaken. Alle Schritte werden von Hand erledigt. Ist eine
            zuständige Person hinterlegt, erhält sie eine Benachrichtigung in CrateDesk, sobald ihr Schritt an der Reihe ist, und kann ihn abhaken.
          </p>
        </div>
      </div>
      <div className="module-tabs" role="tablist" aria-label="Bereich">
        {(Object.keys(tabs) as Tab[]).map(key => (
          <button key={key} type="button" role="tab" aria-selected={tab === key} onClick={() => setTab(key)}>{tabs[key]}</button>
        ))}
      </div>
      {tab === 'instances' ? <InstancesPanel onShowDefinitions={() => setTab('definitions')} /> : <DefinitionsPanel onStarted={() => setTab('instances')} />}
    </div>
  )
}

export default WorkflowsPage
