import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import { documentTotals, formatMoney, formatPercent } from '../../services/finance'
import { quotesApi, shareLink } from '../../services/invoices'
import { formatDateTime } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import { QUOTE_STATUS_LABELS, type Quote, type QuoteStatus } from '../../types/invoice'
import { toast } from '../../utils/toasts'
import { documentLanguageName } from '../Invoices/documentLanguage'
import { Card, Fact, FinancePage, ItemsTable, Loaded, QuoteBadge, showDay, TotalsList } from '../Invoices/financeViews'
import { useDownload, useFinanceAction } from '../Invoices/useFinanceAction'
import { ConvertQuoteDialog } from './ConvertQuoteDialog'
import { ProjectFromQuoteDialog } from './ProjectFromQuoteDialog'
import { QuoteNextSteps } from './QuoteNextSteps'

/** Gleiche Übergänge wie im Dienst; nach der Umwandlung ist das Angebot fest. */
const transitions: Record<QuoteStatus, [QuoteStatus, string][]> = {
  draft: [['sent', 'Als versendet vermerken']],
  sent: [['accepted', 'Als angenommen vermerken'], ['declined', 'Als abgelehnt vermerken'], ['draft', 'Zurückziehen und bearbeiten']],
  accepted: [], declined: [['draft', 'Neu bearbeiten']], expired: [['draft', 'Neu bearbeiten']], cancelled: [],
}

type Dialog = 'send' | 'delete' | 'cancel' | 'convert' | null

function QuoteActions({ quote }: { quote: Quote }) {
  const navigate = useNavigate()
  const { manage } = usePermissions()
  const [dialog, setDialog] = useState<Dialog>(null)
  const close = () => setDialog(null)
  const download = useDownload('PDF konnte nicht geladen werden')
  const status = useFinanceAction({ run: (next: QuoteStatus) => quotesApi.setStatus(quote.id, next), done: next => `Status: ${QUOTE_STATUS_LABELS[next.status]}`, failed: 'Status konnte nicht geändert werden', after: close })
  const send = useFinanceAction({ run: () => quotesApi.send(quote.id), done: `Angebot an ${quote.customer_email} gesendet`, failed: 'Angebot konnte nicht gesendet werden', after: close })
  const remove = useFinanceAction({ run: () => quotesApi.remove(quote.id), done: 'Angebot gelöscht', failed: 'Angebot konnte nicht gelöscht werden', after: () => navigate('/quotes', { replace: true }) })
  const fixed = !!quote.converted_invoice_id
  const button = (label: string, action: () => void, style = 'secondary', busy = false) => <button key={label} type="button" className={`btn btn--${style}`} disabled={busy} onClick={action}>{label}</button>
  return (
    <>
      {button('PDF herunterladen', () => download.mutate({ load: () => quotesApi.pdf(quote.id), name: `${quote.quote_number}.pdf` }), 'secondary', download.isPending)}
      {manage && !fixed && <>
        {quote.status === 'draft' && button('Bearbeiten', () => navigate(`/quotes/${quote.id}/edit`))}
        {transitions[quote.status].map(([next, label]) => button(label, () => status.mutate(next), 'secondary', status.isPending))}
        {quote.status === 'draft' ? button('Löschen', () => setDialog('delete'), 'danger') : quote.status !== 'cancelled' && button('Stornieren', () => setDialog('cancel'), 'danger')}
        {(quote.status === 'draft' || quote.status === 'sent') && quote.customer_email && button('Per E-Mail senden', () => setDialog('send'), 'primary')}
        {quote.status === 'accepted' && button('In Rechnung umwandeln', () => setDialog('convert'), 'primary')}
      </>}
      <ConfirmationDialog isOpen={dialog === 'send'} title="Angebot senden" confirmLabel="Jetzt senden" busy={send.isPending} onClose={close} onConfirm={() => send.mutate()}>
        {quote.quote_number} wird als PDF mit einem Link zum Annehmen oder Ablehnen an {quote.customer_email} gesendet.
      </ConfirmationDialog>
      <ConfirmationDialog isOpen={dialog === 'delete'} title="Angebot löschen" confirmLabel="Angebot löschen" danger busy={remove.isPending} onClose={close} onConfirm={() => remove.mutate()}>
        Der Entwurf {quote.quote_number} wird endgültig gelöscht.
      </ConfirmationDialog>
      <ConfirmationDialog isOpen={dialog === 'cancel'} title="Angebot stornieren" confirmLabel="Angebot stornieren" danger busy={status.isPending} onClose={close} onConfirm={() => status.mutate('cancelled')}>
        Das Angebot wird endgültig ungültig; der Kunde kann es nicht mehr annehmen.
      </ConfirmationDialog>
      {dialog === 'convert' && <ConvertQuoteDialog quote={quote} onClose={close} />}
    </>
  )
}

function CustomerLink({ quote }: { quote: Quote }) {
  const { manage } = usePermissions()
  const copy = async (link: string) => {
    try { await navigator.clipboard.writeText(link); toast.success('Kundenlink kopiert') } catch { toast.info('Bitte den angezeigten Link von Hand kopieren') }
  }
  const share = useFinanceAction({ run: () => quotesApi.share(quote.id), done: 'Kundenlink erstellt', failed: 'Kundenlink konnte nicht erstellt werden' })
  const revoke = useFinanceAction({ run: () => quotesApi.revokeShare(quote.id), done: 'Kundenlink ist nicht mehr gültig', failed: 'Kundenlink konnte nicht zurückgezogen werden' })
  const link = quote.public_token ? shareLink(quote.public_token) : ''
  const usable = quote.status === 'draft' || quote.status === 'sent'
  if (!link && !(manage && usable)) return null
  return (
    <Card title="Kundenlink" actions={manage && <>
      {link ? <button type="button" className="btn btn--secondary btn--sm" disabled={revoke.isPending} onClick={() => revoke.mutate()}>Link zurückziehen</button>
        : <button type="button" className="btn btn--primary btn--sm" disabled={share.isPending} onClick={() => share.mutate()}>Link erstellen</button>}
      {link && <button type="button" className="btn btn--primary btn--sm" onClick={() => void copy(link)}>Link kopieren</button>}
    </>}>
      {link ? <><a href={link} target="_blank" rel="noreferrer">{link}</a><p className="module-hint">Gültig bis {showDay(quote.valid_until)}. Jeder mit diesem Link kann das Angebot sehen und einmal beantworten.</p></>
        : <p className="module-hint">Über den Link kann der Kunde das Angebot ohne Anmeldung ansehen, annehmen oder ablehnen.{quote.status === 'draft' && ' Das Angebot gilt damit als versendet.'}</p>}
    </Card>
  )
}

function QuoteBody({ quote }: { quote: Quote }) {
  const navigate = useNavigate()
  const { manage } = usePermissions()
  const [planning, setPlanning] = useState(false)
  const items = useQuery({ queryKey: ['finance', 'quote-items', quote.id], queryFn: () => quotesApi.items(quote.id) })
  return (
    <>
      {quote.converted_invoice_id && <p className="finance-note">Dieses Angebot wurde in eine Rechnung umgewandelt. <Link to={`/invoices/${quote.converted_invoice_id}`}>Rechnung öffnen</Link></p>}
      {quote.customer_response && (
        <div className="finance-note"><strong>Der Kunde hat das Angebot {quote.customer_response === 'accepted' ? 'angenommen' : 'abgelehnt'}{quote.customer_response_at && ` (${formatDateTime(quote.customer_response_at)})`}.</strong>
          {quote.customer_response_message && <p className="module-text">{quote.customer_response_message}</p>}</div>
      )}
      {planning && <ProjectFromQuoteDialog quote={quote} onClose={() => setPlanning(false)} onOpen={id => navigate(`/projects/${id}`)} />}
      <div className="finance-columns">
        <div>
          {manage && quote.status === 'accepted' && <QuoteNextSteps quote={quote} onCreateProject={() => setPlanning(true)} />}
          <Card title={quote.subject || 'Angebot'}>
            {quote.intro_text && <p className="module-text">{quote.intro_text}</p>}
            <Loaded query={items} failed="Positionen konnten nicht geladen werden">
              {data => {
                const totals = documentTotals(data, quote.discount_pct, quote.kleinunternehmer), same = totals.net === quote.total_net && totals.vat === quote.total_vat
                return <><ItemsTable items={data} /><TotalsList discount={quote.discount_pct} totals={same ? totals : { net: quote.total_net, vat: quote.total_vat, gross: quote.total_gross, groups: [{ rate: quote.vat_rate, net: quote.total_net, vat: quote.total_vat }] }} /></>
              }}
            </Loaded>
            {quote.kleinunternehmer && <p className="module-hint">Keine Umsatzsteuer nach § 19 UStG (Kleinunternehmer).</p>}
            {quote.outro_text && <p className="module-text">{quote.outro_text}</p>}
          </Card>
          {quote.notes && <Card title="Interne Notiz"><p className="module-text">{quote.notes}</p></Card>}
        </div>
        <div>
          <Card title="Angaben">
            <dl className="module-facts">
              <Fact label="Status"><QuoteBadge status={quote.status} /></Fact>
              <Fact label="Sprache">{documentLanguageName(quote.language)}</Fact>
              <Fact label="Angebotsdatum">{showDay(quote.quote_date)}</Fact>
              <Fact label="Gültig bis">{showDay(quote.valid_until)}</Fact>
              <Fact label="Zahlungsziel">{quote.payment_terms_days === 0 ? 'Sofort fällig' : `${quote.payment_terms_days} Tage`}</Fact>
              {quote.cash_discount_pct > 0 && <Fact label="Skonto">{`${formatPercent(quote.cash_discount_pct)} bei Zahlung innerhalb von ${quote.cash_discount_days} Tagen`}</Fact>}
              {quote.deposit > 0 && <Fact label="Kaution">{formatMoney(quote.deposit)}</Fact>}
              {quote.project_id && <Fact label="Projekt"><Link to={`/projects/${quote.project_id}`}>Projekt öffnen</Link></Fact>}
            </dl>
          </Card>
          <Card title="Kunde">
            <div><strong>{quote.customer_name}</strong><p className="module-text">{quote.customer_address || 'Keine Anschrift hinterlegt'}</p></div>
            <dl className="module-facts"><Fact label="E-Mail">{quote.customer_email || 'Nicht hinterlegt'}</Fact></dl>
          </Card>
          <CustomerLink quote={quote} />
        </div>
      </div>
    </>
  )
}

function QuoteDetail() {
  const { id = '' } = useParams()
  const quote = useQuery({ queryKey: ['finance', 'quote', id], queryFn: () => quotesApi.get(id) })
  return (
    <FinancePage title={quote.data?.quote_number ?? 'Angebot'} nav={false} hint={<Link to="/quotes">← Alle Angebote</Link>} actions={quote.data && <QuoteActions key={quote.data.id} quote={quote.data} />}>
      <Loaded query={quote} failed="Angebot konnte nicht geladen werden">{loaded => <QuoteBody quote={loaded} />}</Loaded>
    </FinancePage>
  )
}

export default QuoteDetail
