import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Input } from '../../../components/Form/Input'
import { connectionKeys, federationConnections } from '../../../services/federationConnections'
import { wireError } from '../../../services/moduleWire'
import { tenantApi } from '../../../services/tenant'
import { addressModes, type AddressMode, type OwnProfile } from '../../../types/federationConnection'

interface Props {
  profile: OwnProfile
  submitLabel: string
  onSaved: (profile: OwnProfile) => void
  onCancel: () => void
}

/** Name und Adresse, unter denen Partner das eigene CrateDesk sehen. */
export function OwnProfileForm({ profile, submitLabel, onSaved, onCancel }: Props) {
  const client = useQueryClient()
  const [typedName, setName] = useState<string | null>(profile.name || null)
  const [mode, setMode] = useState<AddressMode>(profile.address_mode === 'default' && !profile.default_address ? 'none' : profile.address_mode)
  const [address, setAddress] = useState(profile.address_mode === 'custom' ? profile.address : '')
  const [problem, setProblem] = useState('')
  // Vorschlag aus den Firmendaten; ohne ihn bleibt das Feld einfach leer.
  const company = useQuery({ queryKey: ['tenant', 'current'], queryFn: tenantApi.current, enabled: !profile.name })
  const name = typedName ?? company.data?.name ?? ''
  const save = useMutation({
    mutationFn: () => federationConnections.saveProfile({ name: name.trim(), address_mode: mode, address: mode === 'custom' ? address.trim() : '' }),
    onSuccess: async saved => {
      client.setQueryData(connectionKeys.profile, saved)
      await client.invalidateQueries({ queryKey: connectionKeys.list })
      onSaved(saved)
    },
    onError: error => setProblem(wireError(error)),
  })
  const submit = (event: FormEvent) => {
    event.preventDefault()
    if (!name.trim()) return setProblem('Bitte den eigenen Firmennamen eintragen.')
    if (mode === 'custom' && !address.trim()) return setProblem('Bitte die Adresse eintragen oder eine andere Auswahl treffen.')
    setProblem('')
    save.mutate()
  }
  const modes = (Object.keys(addressModes) as AddressMode[]).filter(key => key !== 'default' || profile.default_address)
  return (
    <form className="module-ui" onSubmit={submit} noValidate>
      <p>So stellt sich Ihr CrateDesk bei Partnerfirmen vor.</p>
      {problem && <div className="module-alert" role="alert">{problem}</div>}
      <Input label="Eigener Firmenname *" maxLength={255} value={name} onChange={event => setName(event.target.value)} />
      <fieldset className="partner-choices">
        <legend>Wie erreicht der Partner Ihr CrateDesk?</legend>
        {modes.map(key => (
          <label key={key}>
            <input type="radio" name="address-mode" checked={mode === key} onChange={() => setMode(key)} />
            <span>{addressModes[key]}{key === 'default' && `: ${profile.default_address}`}</span>
          </label>
        ))}
      </fieldset>
      {mode === 'custom' && <Input label="Adresse *" type="url" maxLength={300} placeholder="https://lager.example.de" value={address} onChange={event => setAddress(event.target.value)} helperText="Muss mit https beginnen und aus dem Internet erreichbar sein." />}
      {mode === 'none' && <p className="module-hint">Das geht auch: Lassen Sie sich von der anderen Firma einladen. Ihr CrateDesk holt Nachrichten dann selbst dort ab. Mindestens eine der beiden Firmen braucht eine erreichbare Adresse.</p>}
      <div className="module-actions">
        <button type="button" className="btn btn--secondary" onClick={onCancel} disabled={save.isPending}>Abbrechen</button>
        <button type="submit" className="btn btn--primary" disabled={save.isPending}>{save.isPending ? 'Wird gespeichert…' : submitLabel}</button>
      </div>
    </form>
  )
}
