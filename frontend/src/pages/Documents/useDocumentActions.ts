import { useRef } from 'react'
import { businessDocuments } from '../../services/documentLayout'
import { BUSINESS_DOCUMENT_LABELS, type BusinessDocumentKind } from '../../types/documentLayout'
import { useDownload, useFinanceAction } from '../Invoices/useFinanceAction'

/** Erstellt einen nummerierten Beleg und lädt das PDF herunter. */
export function useCreateDocument(source: { quote_id?: string; project_id?: string }) {
  const download = useDownload('Der Beleg konnte nicht geladen werden')
  // Dieselbe Kennung bei einem erneuten Versuch: So entsteht nach einem Verbindungsabbruch kein zweiter Beleg.
  const request = useRef<{ key: string; id: string } | null>(null)
  return useFinanceAction({
    run: ({ kind, packlist = '', language = '' }: { kind: BusinessDocumentKind; packlist?: string; language?: string }) => {
      const key = `${kind}:${packlist}:${language}`
      if (request.current?.key !== key) request.current = { key, id: crypto.randomUUID() }
      return businessDocuments.create({ kind, ...source, ...(packlist ? { packlist_id: packlist } : {}), ...(language ? { language } : {}), request_id: request.current.id })
    },
    done: document => `${BUSINESS_DOCUMENT_LABELS[document.kind]} ${document.number} erstellt`, failed: 'Der Beleg konnte nicht erstellt werden',
    after: document => { request.current = null; download.mutate({ load: () => businessDocuments.pdf(document.id), name: `${document.number}.pdf` }) },
  })
}

/** Schickt eine Auftragsbestätigung an die E-Mail-Adresse aus dem Angebot. */
export function useSendDocument() {
  return useFinanceAction({
    run: (id: string) => businessDocuments.send(id),
    done: document => `${document.number}${document.sent_to ? ` an ${document.sent_to}` : ''} gesendet`, failed: 'Der Beleg konnte nicht gesendet werden',
  })
}
