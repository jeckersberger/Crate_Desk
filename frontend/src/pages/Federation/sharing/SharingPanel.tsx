import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Input } from '../../../components/Form/Input'
import { ConfirmationDialog } from '../../../components/Modal/Modal'
import { federationService } from '../../../services/federation'
import { connectionKeys, federationConnections } from '../../../services/federationConnections'
import { formatMoney } from '../../../services/finance'
import { lendingService, loanKeys } from '../../../services/loans'
import { wireError } from '../../../services/moduleWire'
import { usePermissions } from '../../../services/roles'
import { shareKinds, type Share } from '../../../types/loan'
import { toast } from '../../../utils/toasts'
import { Loaded } from '../../Invoices/financeViews'
import { PartnerSharing } from './PartnerSharing'
import { ShareDialog } from './ShareDialog'
import '../loans/loans.scss'

const nameOf = (share: Share) => share.label || 'Gerät aus einem früheren Angebot'

/** Was Partner sehen und anfragen dürfen. Ohne Schalter und Freigabe ist nichts sichtbar. */
export function SharingPanel() {
  const client = useQueryClient(), { admin } = usePermissions()
  const [editing, setEditing] = useState<Share | 'new' | null>(null), [removing, setRemoving] = useState<Share | null>(null), [search, setSearch] = useState('')
  const enabled = useQuery({ queryKey: loanKeys.enabled, queryFn: lendingService.enabled })
  const shares = useQuery({ queryKey: loanKeys.shares, queryFn: lendingService.shares })
  const partners = useQuery({ queryKey: ['federation', 'partners'], queryFn: federationService.partners })
  const connections = useQuery({ queryKey: connectionKeys.list, queryFn: federationConnections.list })
  const connected = (partners.data ?? []).filter(partner => partner.status === 'active' && connections.data?.some(link => link.id === partner.id && link.state !== 'disconnected'))
  const partnerName = (id: string) => partners.data?.find(partner => partner.id === id)?.partner_name ?? 'Unbekannter Partner'
  const toggle = useMutation({ mutationFn: lendingService.setEnabled, onSuccess: on => { client.setQueryData(loanKeys.enabled, on); toast.success(on ? 'Partner sehen jetzt Ihre Freigaben' : 'Freigaben sind ausgeschaltet') } })
  const remove = useMutation({ mutationFn: (share: Share) => lendingService.removeShare(share.id), onSuccess: () => setRemoving(null), onSettled: () => client.invalidateQueries({ queryKey: loanKeys.shares }) })
  const term = search.trim().toLocaleLowerCase('de')

  return (
    <>
      <Loaded query={enabled} failed="Die Einstellung konnte nicht geladen werden">{on => (
        <section className="module-card loan-switch" aria-label="Geräte für Partner freigeben">
          <label><input type="checkbox" role="switch" checked={toggle.isPending ? toggle.variables : on} disabled={!admin || toggle.isPending} onChange={event => toggle.mutate(event.target.checked)} /> <strong>Geräte für Partner freigeben</strong></label>
          <p className="module-hint">{on ? 'Verbundene Partner können suchen und anfragen, was unten freigegeben ist. Zusagen müssen immer Sie.' : 'Ausgeschaltet: Kein Partner sieht etwas von Ihrem Bestand. Laufende Leihen sind davon nicht betroffen.'}{!admin && ' Umschalten kann ein Administrator.'}</p>
          {toggle.error && <p className="module-alert" role="alert">{wireError(toggle.error)}</p>}
        </section>
      )}</Loaded>
      <div className="module-head">
        <div><h2>Freigaben</h2><p className="module-hint">Eine Kategorie umfasst alle ihre Geräte, auch künftige. Ausnahmen gehen immer vor.</p></div>
        <button type="button" className="btn btn--primary" onClick={() => setEditing('new')}>Freigabe hinzufügen</button>
      </div>
      <Loaded query={shares} failed="Die Freigaben konnten nicht geladen werden">{all => {
        const rows = all.filter(share => `${nameOf(share)} ${share.partner_id ? partnerName(share.partner_id) : ''}`.toLocaleLowerCase('de').includes(term))
        return all.length === 0 ? <p className="module-hint">Noch nichts freigegeben.</p> : <>
          {all.length > 10 && <Input id="share-search" type="search" label="Freigabe suchen" value={search} onChange={event => setSearch(event.target.value)} />}
          <div className="module-table-wrap"><table className="module-table loan-table">
            <thead><tr><th>Was</th><th>Für wen</th><th>Regel</th><th className="is-number">Fester Tagespreis</th><th>Aktion</th></tr></thead>
            <tbody>{rows.map(share => <tr key={share.id}>
              <td>{nameOf(share)}<small>{shareKinds[share.kind]}</small></td>
              <td data-label="Für wen">{share.partner_id ? `Nur ${partnerName(share.partner_id)}` : 'Alle Partner'}</td>
              <td data-label="Regel">{share.excluded ? <span className="is-warning">Ausnahme: nie zeigen</span> : 'Freigegeben'}</td>
              <td className="is-number" data-label="Fester Tagespreis">{share.day_price === null ? '—' : formatMoney(share.day_price)}</td>
              <td><div className="module-actions loan-row-actions">
                <button type="button" className="btn btn--secondary btn--sm" aria-label={`${nameOf(share)} ändern`} onClick={() => setEditing(share)}>Ändern</button>
                <button type="button" className="btn btn--secondary btn--sm" aria-label={`${nameOf(share)} entfernen`} onClick={() => setRemoving(share)}>Entfernen</button></div></td>
            </tr>)}</tbody>
          </table></div>
          {rows.length === 0 && <p className="module-hint">Keine Freigabe passt zur Suche.</p>}
        </>
      }}</Loaded>
      <h2>Partner</h2>
      {partners.error || connections.error ? <p className="module-alert" role="alert">Die Partner konnten nicht geladen werden. {wireError(partners.error ?? connections.error)}</p>
        : connected.length === 0 ? <p className="module-hint">{partners.isPending || connections.isPending ? 'Partner werden geladen…' : 'Noch kein Partner verbunden. Das geht im Reiter „Partnerfirmen“.'}</p>
        : <div className="module-cards">{connected.map(partner => <PartnerSharing key={partner.id} partner={partner} />)}</div>}
      {editing && <ShareDialog share={editing === 'new' ? undefined : editing} partners={connected} onClose={() => setEditing(null)} />}
      {removing && <ConfirmationDialog isOpen title="Freigabe entfernen" confirmLabel="Entfernen" busy={remove.isPending} onClose={() => setRemoving(null)} onConfirm={() => remove.mutate(removing)}>
        <p>{removing.excluded ? `Die Ausnahme „${nameOf(removing)}“ entfällt. Ist das Gerät anders freigegeben, sehen Partner es dann wieder.` : `„${nameOf(removing)}“ wird Partnern nicht mehr gezeigt. Laufende Leihen bleiben bestehen.`}</p>
        {remove.error && <p role="alert">{wireError(remove.error)}</p>}
      </ConfirmationDialog>}
    </>
  )
}
