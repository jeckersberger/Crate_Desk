import type { KeyboardEvent } from 'react'
import type { LucideIcon } from 'lucide-react'

interface ChoiceCardProps { icon: LucideIcon; name: string; description: string; selected?: boolean; badge?: string; onChoose: () => void }

/** Card that acts as a button; `selected` is left out where choosing only opens the next level. */
export default function ChoiceCard({ icon: Icon, name, description, selected, badge, onChoose }: ChoiceCardProps) {
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key !== 'Enter' && event.key !== ' ') return
    event.preventDefault()
    onChoose()
  }
  return (
    <div role="button" tabIndex={0} aria-label={name} aria-pressed={selected} className={`setup-choice ${selected ? 'setup-choice--active' : ''}`} onClick={onChoose} onKeyDown={onKeyDown}>
      <div className="setup-choice__header">
        <div className="setup-choice__icon"><Icon size={20} /></div>
        {selected !== undefined && <div className={`setup-choice__toggle ${selected ? 'setup-choice__toggle--on' : ''}`}><div className="setup-choice__toggle-knob" /></div>}
      </div>
      <div className="setup-choice__name">{name}</div>
      <div className="setup-choice__description">{description}</div>
      {badge && <span className="setup-choice__badge">{badge}</span>}
    </div>
  )
}
