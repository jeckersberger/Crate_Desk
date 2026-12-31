import { useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import { expenseApi } from '../../services/expense'
import { formatDateTime } from '../../services/moduleWire'
import type { Expense, ExpenseReceipt } from '../../types/expense'
import { toast } from '../../utils/toasts'
import { Card, Loaded } from '../Invoices/financeViews'
import { useDownload, useFinanceAction } from '../Invoices/useFinanceAction'

const MAX_BYTES = 10 * 1024 * 1024

export function ReceiptInput({ label, busy = false, small = true, accept = 'application/pdf,image/jpeg,image/png', onFile }: { label: string; busy?: boolean; small?: boolean; accept?: string; onFile: (file: File) => void }) {
  const input = useRef<HTMLInputElement>(null)
  return (
    <div>
      <input ref={input} type="file" accept={accept} hidden aria-label="Belegdatei" onChange={event => {
        const file = event.target.files?.[0]
        event.target.value = ''
        if (!file) return
        if (file.size > MAX_BYTES) toast.error('Datei ist zu groß', 'Die Datei darf höchstens 10 MB groß sein.')
        else onFile(file)
      }} />
      <button type="button" className={`btn btn--secondary${small ? ' btn--sm' : ''}`} disabled={busy} onClick={() => input.current?.click()}>{busy ? 'Wird hochgeladen…' : label}</button>
    </div>
  )
}

const size = (bytes: number) => bytes < 1024 * 1024 ? `${Math.max(1, Math.round(bytes / 1024))} KB` : `${(bytes / 1024 / 1024).toLocaleString('de-DE', { maximumFractionDigits: 1 })} MB`

export function Receipts({ expense, manage }: { expense: Expense; manage: boolean }) {
  const [removing, setRemoving] = useState<ExpenseReceipt | null>(null)
  const receipts = useQuery({ queryKey: ['finance', 'receipts', expense.id], queryFn: () => expenseApi.receipts(expense.id) })
  const download = useDownload('Beleg konnte nicht geladen werden')
  const add = useFinanceAction({ run: (file: File) => expenseApi.addReceipt(expense.id, file), done: receipt => `Beleg ${receipt.file_name} gespeichert`, failed: 'Beleg konnte nicht gespeichert werden' })
  const remove = useFinanceAction({ run: (id: string) => expenseApi.removeReceipt(expense.id, id), done: 'Beleg gelöscht', failed: 'Beleg konnte nicht gelöscht werden', after: () => setRemoving(null) })
  return (
    <Card title="Belege" actions={manage && <ReceiptInput label="Beleg hinzufügen" busy={add.isPending} onFile={file => add.mutate(file)} />}>
      <Loaded query={receipts} failed="Belege konnten nicht geladen werden">
        {rows => rows.length === 0 ? <p className="module-hint">Noch kein Beleg hinterlegt.</p> : (
          <ul className="module-history">
            {rows.map(receipt => (
              <li key={receipt.id}>
                <strong>{receipt.file_name}</strong>
                <span>{receipt.available ? `${size(receipt.file_size)}, ${formatDateTime(receipt.created_at)}` : 'Die Datei wurde früher nicht mitgespeichert. Bitte erneut hochladen.'}</span>
                <div className="module-actions">
                  {receipt.available && <button type="button" className="btn btn--secondary btn--sm" disabled={download.isPending} onClick={() => download.mutate({ load: () => expenseApi.downloadReceipt(expense.id, receipt.id), name: receipt.file_name })}>Herunterladen</button>}
                  {manage && expense.status !== 'approved' && expense.status !== 'cancelled' && <button type="button" className="btn btn--secondary btn--sm" onClick={() => setRemoving(receipt)}>Löschen</button>}
                </div>
              </li>
            ))}
          </ul>
        )}
      </Loaded>
      <ConfirmationDialog isOpen={!!removing} title="Beleg löschen" confirmLabel="Beleg löschen" danger busy={remove.isPending} onClose={() => setRemoving(null)} onConfirm={() => removing && remove.mutate(removing.id)}>
        {removing?.file_name} wird endgültig gelöscht.
      </ConfirmationDialog>
    </Card>
  )
}
