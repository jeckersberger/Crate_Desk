import type { LayoutRules, LayoutStyle } from '../../../types/documentLayout'
import { CheckField, NumberField, Section, SelectField, TextField } from './fields'

interface StyleProps { style: LayoutStyle; rules: LayoutRules; onChange: (change: Partial<LayoutStyle>) => void }

const LOGO_POSITIONS = [{ key: 'left', label: 'Links' }, { key: 'center', label: 'Mitte' }, { key: 'right', label: 'Rechts' }, { key: 'none', label: 'Kein Logo drucken' }]
const WINDOWS = [{ key: 'B', label: 'Normal (Form B)' }, { key: 'A', label: 'Weiter oben (Form A)' }]
const TABLE_HEADERS = [{ key: 'filled', label: 'Farbig gefüllt' }, { key: 'lines', label: 'Mit Linien' }, { key: 'plain', label: 'Schlicht' }]

export function LookSection({ style, rules, onChange }: StyleProps) {
  return (
    <Section title="Aussehen" open>
      <div className="sp-grid">
        <SelectField label="Position des Logos" value={style.logo_position} choices={LOGO_POSITIONS} onChange={logo_position => onChange({ logo_position })} />
        <NumberField label="Breite des Logos in mm" value={style.logo_width} min={15} max={90} onChange={logo_width => onChange({ logo_width })} />
        <div className="sp-field">
          <label className="sp-label" htmlFor="layout-color">Firmenfarbe</label>
          <input id="layout-color" className="layout-color" type="color" value={style.accent_color.toLowerCase()} onChange={event => onChange({ accent_color: event.target.value.toUpperCase() })} />
        </div>
        <SelectField label="Schrift" value={style.font} choices={rules.fonts} onChange={font => onChange({ font })} />
        <NumberField label="Schriftgröße" value={style.font_size} min={8} max={12} step={0.5} onChange={font_size => onChange({ font_size })} />
        <SelectField label="Adressfenster" value={style.window} choices={WINDOWS} hint="Nach DIN 5008; beide passen in Fensterumschläge." onChange={window => onChange({ window })} />
        <SelectField label="Kopf der Tabelle" value={style.table_header} choices={TABLE_HEADERS} onChange={table_header => onChange({ table_header })} />
        <div className="sp-field">
          <CheckField label="Linien zwischen den Zeilen" checked={style.row_lines} onChange={row_lines => onChange({ row_lines })} />
          <CheckField label="Jede zweite Zeile hinterlegen" checked={style.row_stripes} onChange={row_stripes => onChange({ row_stripes })} />
        </div>
      </div>
    </Section>
  )
}

export function PlacementSection({ style, rules, onChange }: StyleProps) {
  return (
    <Section title="Platz der Pflichtangaben">
      <p className="layout-hint">Diese Angaben können Sie verschieben, aber nicht entfernen. Am selben Platz stehen sie untereinander. Die Kundenanschrift bleibt immer im Fenster des Briefumschlags.</p>
      <div className="sp-grid">
        {rules.blocks.map(block => (
          <SelectField key={block.key} label={block.label} value={style.blocks[block.key] ?? ''} hint={block.reason}
            choices={rules.slots.filter(slot => block.slots.includes(slot.key))} onChange={slot => onChange({ blocks: { ...style.blocks, [block.key]: slot } })} />
        ))}
      </div>
    </Section>
  )
}

export function FooterSection({ style, rules, onChange }: StyleProps) {
  const change = (index: number, text: string) => {
    const footer = Array.from({ length: 4 }, (_, column) => column === index ? text : style.footer[column] ?? '')
    while (footer.length > 0 && !footer[footer.length - 1]) footer.pop()
    onChange({ footer })
  }
  return (
    <Section title="Fußzeile">
      <p className="layout-hint">Eigener Text für bis zu vier Spalten. Er steht unter den Pflichtangaben, die Sie dort platziert haben. Leere Spalten fallen weg.</p>
      <div className="sp-grid">
        {[0, 1, 2, 3].map(index => <TextField key={index} label={`Fußzeile, Spalte ${index + 1}`} value={style.footer[index] ?? ''} placeholders={rules.placeholders} maxLength={rules.max_footer} onChange={text => change(index, text)} />)}
      </div>
    </Section>
  )
}
