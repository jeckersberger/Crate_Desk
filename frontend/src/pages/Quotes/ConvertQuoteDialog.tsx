import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'
import { Input } from '../../components/Form/Input'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import { projectApi } from '../../services/api'
import { formatMoney } from '../../services/finance'
import { quotesApi } from '../../services/invoices'
import type { Quote } from '../../types/invoice'
import { useFinanceAction } from '../Invoices/useFinanceAction'
import { rentalPeriod } from './quotePositions'

/** Letzter Tag des Projekts, sonst das Mietende aus den Positionen. */
async function lastDay(quote: Quote): Promise<string> {
  const project = quote.project_id ? await projectApi.getById(quote.project_id) : null
  return project?.end_date || rentalPeriod(await quotesApi.items(quote.id)).end
}

export function ConvertQuoteDialog({ quote, onClose }: { quote: Quote; onClose: () => void }) {
  const navigate = useNavigate()
  const [entered, setEntered] = useState<string | null>(null)
  // Der Vorschlag ist nur eine Hilfe; ohne ihn bleibt das Feld leer.
  const suggestion = useQuery({ queryKey: ['finance', 'quote-last-day', quote.id], queryFn: () => lastDay(quote), retry: false })
  const day = entered ?? suggestion.data ?? ''
  const convert = useFinanceAction({ run: () => quotesApi.convert(quote.id, day), done: 'Rechnungsentwurf aus dem Angebot angelegt', failed: 'Umwandlung fehlgeschlagen', after: invoice => navigate(`/invoices/${invoice.id}`) })
  return (
    <ConfirmationDialog isOpen title="In Rechnung umwandeln" confirmLabel="Rechnungsentwurf anlegen" busy={convert.isPending} incomplete={suggestion.isLoading} onClose={onClose} onConfirm={() => convert.mutate()}>
      <p>Aus dem Angebot über {formatMoney(quote.total_gross)} entsteht ein Rechnungsentwurf. Das Angebot kann danach nicht mehr geändert werden.</p>
      <Input label="Leistungsdatum" type="date" value={day} onChange={event => setEntered(event.target.value)} helperText="In der Regel der letzte Tag des Auftrags. Bleibt das Feld leer, gilt das Rechnungsdatum." />
    </ConfirmationDialog>
  )
}
