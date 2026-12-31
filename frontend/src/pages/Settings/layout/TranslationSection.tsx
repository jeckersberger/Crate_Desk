import type { LayoutContent, LayoutRules, LayoutSettings, LayoutStyle } from '../../../types/documentLayout'
import { InputField, Section, TextField } from './fields'

interface OwnText { text: string; limit: number }

/** Eigene Texte eines Belegs, für die CrateDesk keine Übersetzung mitbringt. */
function ownTexts(rules: LayoutRules, language: string, style: LayoutStyle, content: LayoutContent): OwnText[] {
  const all: OwnText[] = [
    ...[content.intro, content.closing, content.payment_terms].map(text => ({ text, limit: rules.max_text })),
    ...content.texts.flatMap(({ title, text }) => [{ text: title, limit: 100 }, { text, limit: rules.max_text }]),
    ...content.columns.map(({ label }) => ({ text: label, limit: 30 })), ...style.footer.map(text => ({ text, limit: rules.max_footer })),
  ]
  const found = new Map<string, OwnText>()
  for (const { text, limit } of all) {
    const key = text.trim()
    if (key && !rules.wording[language]?.[key]) found.set(key, { text: key, limit: Math.min(limit, found.get(key)?.limit ?? limit) })
  }
  return [...found.values()]
}

interface TranslationProps { rules: LayoutRules; language: string; settings: LayoutSettings; style: LayoutStyle; content: LayoutContent; onChange: (translations: LayoutSettings['translations']) => void }

export function TranslationSection({ rules, language, settings, style, content, onChange }: TranslationProps) {
  const name = rules.languages.find(entry => entry.key === language)?.label ?? language
  const texts = ownTexts(rules, language, style, content), translated = settings.translations?.[language] ?? {}
  const missing = texts.filter(({ text }) => !translated[text]?.trim()).length
  const change = (text: string, value: string) => onChange({ ...settings.translations, [language]: { ...translated, [text]: value } })
  return (
    <Section title={`Eigene Texte übersetzen: ${name}`} open>
      {texts.length === 0 ? <p className="layout-hint">Dieser Beleg hat keine eigenen Texte. Alles andere übersetzt CrateDesk selbst.</p> : <>
        <p className="layout-hint">{missing > 0 ? 'Ohne Übersetzung erscheint der deutsche Text.' : 'Alle eigenen Texte dieses Belegs sind übersetzt.'} Ändern Sie später den deutschen Text, tragen Sie die Übersetzung bitte neu ein.</p>
        {texts.map(({ text, limit }) => limit < rules.max_footer
          ? <InputField key={text} label={text} value={translated[text] ?? ''} maxLength={limit} onChange={value => change(text, value)} />
          : <TextField key={text} label={text} value={translated[text] ?? ''} placeholders={rules.placeholders} maxLength={limit} onChange={value => change(text, value)} />)}
      </>}
    </Section>
  )
}
