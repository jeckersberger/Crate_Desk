import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ConfirmationDialog } from '../../../components/Modal/Modal'
import { routeApi } from '../../../services/route'
import { transportError } from '../../../services/transport'
import { SettingPage } from '../SettingPage'
import '../Settings.scss'

const KEY = ['transport', 'route-settings']

export default function RoutePlanningPage() {
  const client = useQueryClient()
  const [key, setKey] = useState(''), [removing, setRemoving] = useState(false)
  const settings = useQuery({ queryKey: KEY, queryFn: routeApi.settings })
  const save = useMutation({ mutationFn: () => routeApi.saveKey(key), onSuccess: saved => { client.setQueryData(KEY, saved); setKey('') } })
  const remove = useMutation({ mutationFn: routeApi.removeKey, onSuccess: saved => { client.setQueryData(KEY, saved); save.reset() } })
  const error = save.error ?? remove.error
  const configured = settings.data?.configured === true
  return (
    <SettingPage title="Routenplanung" intro="Berechnet Kilometer und Fahrzeit für Touren und Fahrtkosten automatisch." loading={settings.isLoading} loadError={settings.error} reload={() => void settings.refetch()}>
      <div className="sp-card"><h3 className="sp-card__title">{configured ? 'Routenplanung ist eingerichtet' : 'Routenplanung einrichten'}</h3>
        <p>CrateDesk nutzt openrouteservice, einen Dienst des HeiGIT-Instituts in Heidelberg. Sie brauchen dort ein eigenes Konto mit einem Schlüssel. Bitte prüfen Sie vorher die Nutzungsbedingungen und das Tageskontingent.</p>
        <ol>
          <li>Konto anlegen: <a href="https://account.heigit.org" target="_blank" rel="noopener noreferrer">account.heigit.org</a></li>
          <li>Den Schlüssel dort kopieren und hier einfügen. Er wird verschlüsselt gespeichert und nicht wieder angezeigt.</li>
          <li>Bei jedem Fahrzeug den Preis je km eintragen.</li>
        </ol>
        <p>Datenschutz: Für jede Strecke werden nur Start- und Zieladresse an den Dienst gesendet, keine Namen. Nehmen Sie das in Ihre Datenschutzerklärung auf. Ohne Schlüssel verlässt keine Adresse diesen Server; Kilometer tragen Sie dann von Hand ein.</p>
        <form onSubmit={event => { event.preventDefault(); remove.reset(); save.mutate() }}>
          <div className="sp-field">
            <label className="sp-label" htmlFor="route-key">{configured ? 'Neuer Schlüssel' : 'Schlüssel'}</label>
            <input id="route-key" className="sp-input" type="password" autoComplete="off" maxLength={1000} value={key} onChange={event => setKey(event.target.value)} />
          </div>
          <div className="sp-footer">
            {save.isSuccess && <span className="sp-msg--success" role="status">Der Schlüssel funktioniert und ist gespeichert.</span>}
            {error && <span className="sp-msg--error" role="alert">{transportError(error)}</span>}
            {configured && <button type="button" className="sp-btn sp-btn--secondary" disabled={remove.isPending} onClick={() => setRemoving(true)}>Schlüssel entfernen</button>}
            <button type="submit" className="sp-btn sp-btn--primary" disabled={save.isPending || key.trim().length < 16}>{save.isPending ? 'Wird geprüft…' : 'Prüfen und speichern'}</button>
          </div>
        </form>
      </div>
      <ConfirmationDialog isOpen={removing} title="Schlüssel entfernen" confirmLabel="Entfernen" danger onClose={() => setRemoving(false)} onConfirm={() => { setRemoving(false); remove.mutate() }}>
        Kilometer werden dann nicht mehr automatisch berechnet. Bereits gespeicherte Strecken bleiben erhalten.
      </ConfirmationDialog>
    </SettingPage>
  )
}
