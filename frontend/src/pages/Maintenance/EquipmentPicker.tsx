import { useEffect, useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { getEquipment, searchEquipment, type EquipmentInfo } from '../../services/maintenance'
import { wireError } from '../../services/moduleWire'

interface EquipmentPickerProps {
  value: string
  onChange: (id: string) => void
  label?: string
  placeholder?: string
  error?: string
}

/** Geräteauswahl mit Serversuche, damit auch bei großen Beständen jedes Gerät erreichbar ist. */
export function EquipmentPicker({ value, onChange, label = 'Equipment', placeholder = 'Bitte auswählen', error }: EquipmentPickerProps) {
  const id = useId()
  const [term, setTerm] = useState('')
  const [search, setSearch] = useState('')
  useEffect(() => {
    const timer = setTimeout(() => setSearch(term.trim()), 300)
    return () => clearTimeout(timer)
  }, [term])

  const results = useQuery({ queryKey: ['maintenance', 'equipment-search', search], queryFn: ({ signal }) => searchEquipment(search, signal) })
  const items = results.data?.items ?? []
  const [chosen, setChosen] = useState<EquipmentInfo>()
  // Eine Auswahl von außen (Link vom Gerät) steht nicht unbedingt in den Treffern.
  const preset = useQuery({ queryKey: ['maintenance', 'equipment-one', value], queryFn: () => getEquipment(value), enabled: !!value && chosen?.id !== value })
  const selected = chosen?.id === value ? chosen : preset.data
  const options = selected && value && !items.some(item => item.id === value) ? [selected, ...items] : items

  let hint: string | undefined
  if (results.isFetching) hint = 'Wird gesucht…'
  else if (results.data && !items.length) hint = 'Keine Treffer.'
  else if (results.data && results.data.total > items.length) hint = `${items.length} von ${results.data.total} Geräten. Suche verfeinern, um weitere zu sehen.`

  return (
    <div className="module-grid">
      <Input id={`${id}-search`} type="search" label="Gerät suchen" placeholder="Name, Barcode oder Seriennummer" maxLength={200}
        value={term} onChange={event => setTerm(event.target.value)} helperText={hint} />
      <Select id={`${id}-choice`} label={label} placeholder={placeholder} value={value}
        options={options.map(item => ({ value: item.id, label: item.detail ? `${item.name} (${item.detail})` : item.name }))}
        error={error || (results.error ? wireError(results.error) : undefined)}
        onChange={event => {
          setChosen(options.find(item => item.id === event.target.value))
          onChange(event.target.value)
        }} />
    </div>
  )
}
