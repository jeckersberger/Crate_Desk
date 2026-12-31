import { useState } from 'react'
import { Monitor, Package, Sofa, Truck, Wrench, type LucideIcon } from 'lucide-react'
import { INDUSTRY_GROUPS, INDUSTRY_PROFILES } from '../../../config/industryProfiles'
import { modulesFor, type StepProps } from '../setupForm'
import ChoiceCard from './ChoiceCard'

const GROUP_ICONS: Record<string, LucideIcon> = { Monitor, Wrench, Sofa, Truck, Package }

export default function IndustryStep({ form, change }: StepProps) {
  const [groupId, setGroupId] = useState<string | null>(null)
  const group = INDUSTRY_GROUPS.find(candidate => candidate.id === groupId)
  return (
    <div className="setup-step">
      <h2 className="setup-step__title">Was vermieten oder verleihen Sie?</h2>
      <p className="setup-step__description">Die Branche bestimmt Begriffe, vorgeschlagene Kategorien, Felder und Prüfungen.</p>
      {!group ? (
        <div className="setup-choices">
          {INDUSTRY_GROUPS.map(({ id, icon, label, profiles }) => (
            <ChoiceCard key={id} icon={GROUP_ICONS[icon] ?? Package} name={label} description={`${profiles.length} Branchen`} onChoose={() => setGroupId(id)} />
          ))}
        </div>
      ) : (
        <>
          <button type="button" className="setup-actions__button setup-actions__button--secondary" style={{ marginBottom: '1rem', flex: 'none', width: 'auto', padding: '0.4rem 1rem', fontSize: '0.85rem' }} onClick={() => setGroupId(null)}>
            Zurück zur Gruppenauswahl
          </button>
          <div className="setup-choices">
            {group.profiles.map(id => INDUSTRY_PROFILES[id] && (
              <ChoiceCard key={id} icon={Package} name={INDUSTRY_PROFILES[id].label} description={`${INDUSTRY_PROFILES[id].categories.slice(0, 4).map(category => category.name).join(', ')} …`} selected={form.industry === id} onChoose={() => change({ industry: id, modules: modulesFor(id) })} />
            ))}
          </div>
        </>
      )}
      <p className="setup-step__hint">Ausgewählt: <strong>{INDUSTRY_PROFILES[form.industry]?.label}</strong>. Sie können dies jederzeit in den Einstellungen ändern.</p>
    </div>
  )
}
