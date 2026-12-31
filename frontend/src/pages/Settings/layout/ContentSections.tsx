import type { LayoutContent, LayoutRules, LayoutText } from '../../../types/documentLayout'
import { CheckField, InputField, MoveButtons, moved, NumberField, Section, SelectField, TextField } from './fields'

export type DocumentRule = LayoutRules['documents'][number]
interface ContentProps { rule: DocumentRule; content: LayoutContent; onChange: (change: Partial<LayoutContent>) => void }

const CONTACTS = [{ key: 'author', label: 'Wer den Beleg erstellt hat' }, { key: 'fixed', label: 'Immer dieselbe Person' }]

export function DetailsSection({ rule, content, onChange }: ContentProps) {
  const contact = content.contact
  const change = (value: Partial<LayoutContent['contact']>) => onChange({ contact: { ...contact, ...value } })
  return (
    <Section title="Angaben ein- und ausschalten">
      <div className="layout-checks">
        {rule.options.map(option => <CheckField key={option.key} label={option.label} hint={option.hint} checked={content.options[option.key] ?? false} onChange={checked => onChange({ options: { ...content.options, [option.key]: checked } })} />)}
      </div>
      {content.options.contact_person && (
        <div className="sp-grid">
          <SelectField label="Wer steht als Ansprechpartner auf dem Beleg?" value={contact.mode} choices={CONTACTS} onChange={mode => change({ mode })} />
          {contact.mode === 'fixed' && <>
            <InputField label="Name des Ansprechpartners" value={contact.name} maxLength={100} onChange={name => change({ name })} />
            <InputField label="Telefon des Ansprechpartners" type="tel" value={contact.phone} maxLength={100} onChange={phone => change({ phone })} />
            <InputField label="E-Mail des Ansprechpartners" type="email" value={contact.email} maxLength={100} onChange={email => change({ email })} />
          </>}
        </div>
      )}
      <h4>Steht immer auf dem Beleg</h4>
      <ul className="layout-always">{rule.always.map(entry => <li key={entry.key}><strong>{entry.label}</strong><p className="layout-hint">{entry.reason}</p></li>)}</ul>
    </Section>
  )
}

export function ColumnsSection({ rule, content, onChange }: ContentProps) {
  const columns = content.columns
  if (rule.columns.length === 0) return null
  const change = (index: number, value: Partial<LayoutContent['columns'][number]>) => onChange({ columns: columns.map((column, at) => at === index ? { ...column, ...value } : column) })
  return (
    <Section title="Spalten der Tabelle">
      <p className="layout-hint">Die Breiten gelten im Verhältnis zueinander und füllen immer die ganze Seite.</p>
      <ol className="layout-list">
        {columns.map((column, index) => {
          const known = rule.columns.find(entry => entry.key === column.key), name = known?.label ?? column.label
          return (
            <li key={column.key} aria-label={`Spalte ${name}`}>
              <div className="layout-list__head">
                <CheckField label={name} checked={column.visible} reason={known?.reason} onChange={visible => change(index, { visible })} />
                <MoveButtons name={`Spalte ${name}`} index={index} count={columns.length} onMove={by => onChange({ columns: moved(columns, index, by) })} />
              </div>
              <div className="sp-grid">
                <InputField label={`Überschrift für „${name}“`} value={column.label} maxLength={30} onChange={label => change(index, { label })} />
                <NumberField label={`Breite von „${name}“`} value={column.width} min={5} max={80} onChange={width => change(index, { width })} />
              </div>
            </li>
          )
        })}
      </ol>
    </Section>
  )
}

export function TextsSection({ rule, rules, content, onChange }: ContentProps & { rules: LayoutRules }) {
  const text = (label: string, key: 'intro' | 'closing' | 'payment_terms', hint?: string) => <TextField label={label} value={content[key]} hint={hint} placeholders={rules.placeholders} maxLength={rules.max_text} onChange={value => onChange({ [key]: value })} />
  return (
    <Section title="Texte">
      {text('Einleitung', 'intro', 'Steht vor den Positionen.')}
      {text('Schlusstext', 'closing', 'Steht nach den Summen.')}
      {rule.options.some(option => option.key === 'payment_terms') && text('Zahlungsbedingungen', 'payment_terms', 'Leer lassen für den üblichen Text mit Fälligkeit und Zahlungsziel.')}
      <TextBlocks rules={rules} texts={content.texts} onChange={texts => onChange({ texts })} />
    </Section>
  )
}

function TextBlocks({ rules, texts, onChange }: { rules: LayoutRules; texts: LayoutText[]; onChange: (texts: LayoutText[]) => void }) {
  const change = (index: number, value: Partial<LayoutText>) => onChange(texts.map((text, at) => at === index ? { ...text, ...value } : text))
  return (
    <>
      <h4>Eigene Textblöcke</h4>
      <p className="layout-hint">Zum Beispiel Hinweise zu Kaution, Haftung oder Öffnungszeiten. Blöcke am selben Platz erscheinen in dieser Reihenfolge.</p>
      <ol className="layout-list">
        {texts.map((text, index) => {
          const name = `Textblock ${index + 1}`
          return (
            <li key={index} aria-label={name}>
              <div className="layout-list__head">
                <CheckField label={`${name} drucken`} checked={text.enabled} onChange={enabled => change(index, { enabled })} />
                <MoveButtons name={name} index={index} count={texts.length} onMove={by => onChange(moved(texts, index, by))} />
                <button type="button" className="sp-btn sp-btn--danger" aria-label={`${name} löschen`} onClick={() => onChange(texts.filter((_, at) => at !== index))}>Löschen</button>
              </div>
              <div className="sp-grid">
                <InputField label="Überschrift (freiwillig)" value={text.title} maxLength={100} onChange={title => change(index, { title })} />
                <SelectField label="Platz auf dem Beleg" value={text.position} choices={rules.positions} onChange={position => change(index, { position })} />
              </div>
              <TextField label={`Inhalt von ${name}`} value={text.text} placeholders={rules.placeholders} maxLength={rules.max_text} onChange={value => change(index, { text: value })} />
            </li>
          )
        })}
      </ol>
      <button type="button" className="sp-btn sp-btn--secondary" disabled={texts.length >= rules.max_texts} onClick={() => onChange([...texts, { enabled: true, title: '', text: '', position: 'after_totals' }])}>Textblock hinzufügen</button>
      {texts.length >= rules.max_texts && <p className="layout-hint">Mehr als {rules.max_texts} Textblöcke sind nicht möglich.</p>}
    </>
  )
}
