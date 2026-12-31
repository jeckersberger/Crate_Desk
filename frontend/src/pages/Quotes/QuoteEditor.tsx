import { useEffect, useRef, useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { Input } from '../../components/Form/Input'
import { TextArea } from '../../components/Form/TextArea'
import { addDays, financeDefaults, moneyInput, parseMoney, today } from '../../services/finance'
import { quotesApi } from '../../services/invoices'
import { wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import type { QuoteInput } from '../../types/invoice'
import { CashDiscountFields, CustomerFields, TaxFields } from '../Invoices/DocumentFields'
import { draftFrom, draftFromProject, emptyDraft, readDraft, type DocumentDraft } from '../Invoices/documentDraft'
import { LinesEditor } from '../Invoices/LinesEditor'
import { Card, FinancePage, Loaded } from '../Invoices/financeViews'
import { useFinanceAction } from '../Invoices/useFinanceAction'
import { quoteTexts, translateQuoteTexts } from '../Invoices/documentLanguage'

interface QuoteTexts { subject: string; intro_text: string; outro_text: string; quote_date: string; valid_until: string; terms: string; deposit: string }
interface QuoteDraft { document: DocumentDraft; texts: QuoteTexts; hint: string }

async function loadDraft(id: string | undefined, projectId: string | null): Promise<QuoteDraft> {
  if (id) {
    const [quote, items] = await Promise.all([quotesApi.get(id), quotesApi.items(id)])
    if (quote.status !== 'draft') throw new Error('Nur Entwürfe können bearbeitet werden. Ein versendetes Angebot muss zuerst zurückgezogen werden.')
    return { document: draftFrom(quote, items), hint: '', texts: { subject: quote.subject, intro_text: quote.intro_text, outro_text: quote.outro_text, quote_date: quote.quote_date, valid_until: quote.valid_until, terms: String(quote.payment_terms_days), deposit: quote.deposit ? moneyInput(quote.deposit) : '' } }
  }
  const defaults = await financeDefaults(), day = today()
  const blank = emptyDraft(defaults.taxFree, defaults)
  const project = projectId ? await draftFromProject(blank, projectId) : null
  const document = project?.draft ?? blank
  return {
    document, hint: project?.hint ?? '',
    texts: { ...quoteTexts(document.language, document.project?.name), quote_date: day, valid_until: addDays(day, 30), terms: String(defaults.termDays), deposit: '' },
  }
}

function QuoteForm({ id, initial }: { id?: string; initial: QuoteDraft }) {
  const navigate = useNavigate()
  const [document, setDocument] = useState(initial.document)
  const [texts, setTexts] = useState(initial.texts)
  const [problem, setProblem] = useState('')
  const { language, project } = document, shown = useRef(language)
  useEffect(() => {
    const from = shown.current
    shown.current = language
    if (from !== language) setTexts(current => translateQuoteTexts(current, from, language, project?.name))
  }, [language, project?.name])
  const save = useFinanceAction({
    run: (input: QuoteInput) => id ? quotesApi.update(id, input) : quotesApi.create(input),
    done: quote => `Angebot ${quote.quote_number} gespeichert`, failed: 'Angebot konnte nicht gespeichert werden', after: quote => navigate(`/quotes/${quote.id}`),
  })
  const field = (name: keyof QuoteTexts) => ({ id: `quote-${name}`, value: texts[name], onChange: (event: { target: { value: string } }) => { const { value } = event.target; setTexts(current => ({ ...current, [name]: value })) } })

  const submit = (event: FormEvent) => {
    event.preventDefault()
    setProblem('')
    try {
      const { terms, deposit: agreed, ...rest } = texts, days = /^\d{1,3}$/.test(terms.trim()) ? Number(terms) : -1, deposit = parseMoney(agreed.trim() || '0')
      if (!rest.quote_date || !rest.valid_until || rest.valid_until < rest.quote_date) throw new Error('Die Gültigkeit darf nicht vor dem Angebotsdatum enden.')
      if (days < 0 || days > 365) throw new Error('Das Zahlungsziel muss zwischen 0 und 365 Tagen liegen.')
      if (deposit === null || deposit < 0) throw new Error('Bitte für die Kaution einen gültigen Betrag eingeben oder das Feld leer lassen.')
      const input = readDraft(document)
      if (input.cash_discount_days > days) throw new Error('Die Skontofrist darf nicht länger sein als das Zahlungsziel.')
      save.mutate({ ...input, ...rest, subject: rest.subject.trim(), payment_terms_days: days, deposit })
    } catch (error) { setProblem(wireError(error)) }
  }

  return (
    <form className="module-ui finance-ui" onSubmit={submit} noValidate>
      {initial.hint && <p className="finance-note" role="note">{initial.hint}</p>}
      <div className="finance-columns">
        <div>
          <CustomerFields draft={document} onChange={setDocument} vatId={false} />
          <LinesEditor draft={document} onChange={setDocument} />
        </div>
        <div>
          <Card title="Angebotsangaben">
            <Input label="Betreff" maxLength={200} {...field('subject')} />
            <Input label="Angebotsdatum *" type="date" {...field('quote_date')} />
            <Input label="Gültig bis *" type="date" {...field('valid_until')} />
            <Input label="Zahlungsziel (Tage)" inputMode="numeric" {...field('terms')} />
            <CashDiscountFields draft={document} onChange={setDocument} />
            <Input label="Kaution (€)" inputMode="decimal" placeholder="keine" {...field('deposit')} />
            <TaxFields draft={document} onChange={setDocument} />
            <TextArea label="Einleitung" rows={3} maxLength={5000} {...field('intro_text')} />
            <TextArea label="Schlusstext" rows={3} maxLength={5000} {...field('outro_text')} />
            <TextArea id="quote-notes" label="Interne Notiz (nicht für den Kunden)" rows={3} maxLength={5000} value={document.notes} onChange={event => { const { value } = event.target; setDocument(current => ({ ...current, notes: value })) }} />
          </Card>
          {problem && <div className="module-alert" role="alert">{problem}</div>}
          {save.error && !problem && <div className="module-alert" role="alert">{wireError(save.error)}</div>}
          <div className="module-actions">
            <button type="button" className="btn btn--secondary" disabled={save.isPending} onClick={() => navigate(id ? `/quotes/${id}` : '/quotes')}>Abbrechen</button>
            <button type="submit" className="btn btn--primary" disabled={save.isPending}>{save.isPending ? 'Wird gespeichert…' : 'Angebot speichern'}</button>
          </div>
        </div>
      </div>
    </form>
  )
}

function QuoteEditor() {
  const { id } = useParams()
  const [params] = useSearchParams()
  const { manage } = usePermissions()
  const projectId = id ? null : params.get('project')
  const draft = useQuery({ queryKey: ['quote-draft', id ?? 'new', projectId], queryFn: () => loadDraft(id, projectId), enabled: manage, gcTime: 0, staleTime: Infinity, refetchOnWindowFocus: false })
  return (
    <FinancePage title={id ? 'Angebot bearbeiten' : 'Neues Angebot'} nav={false}>
      {manage ? <Loaded query={draft} failed="Angebot kann nicht bearbeitet werden">{initial => <QuoteForm key={id ?? projectId ?? 'new'} id={id} initial={initial} />}</Loaded>
        : <div className="module-alert" role="alert">Angebote dürfen nur Administratoren und Manager bearbeiten.</div>}
    </FinancePage>
  )
}

export default QuoteEditor
