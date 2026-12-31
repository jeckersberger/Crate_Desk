import type { ChecklistItem } from '../../types/maintenance'

export function Checklist({ items, onChange, disabled = false }: { items: ChecklistItem[]; onChange: (items: ChecklistItem[]) => void; disabled?: boolean }) {
  const done = items.filter(item => item.done).length
  return (
    <div>
      <p className="module-hint">{done} von {items.length} Prüfpunkten erledigt</p>
      {items.map((item, index) => (
        <label key={index} className="maintenance-check">
          <input type="checkbox" checked={item.done} disabled={disabled}
            onChange={event => onChange(items.map((current, at) => at === index ? { ...current, done: event.target.checked } : current))} />
          {item.text}
        </label>
      ))}
    </div>
  )
}
