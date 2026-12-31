import { useState } from 'react'
import { SearchPicker, type PickerItem } from '../../components/SearchPicker/SearchPicker'
import { api } from '../../services/api'
import { captureCountSelection, countEquipmentPage } from '../../services/countEquipment'
import { readProjectPage } from '../../services/projectReads'

const sources = {
  equipment: async (term: string, signal: AbortSignal) => {
    const page = await countEquipmentPage(captureCountSelection(), term, 1, signal)
    return { total: page.total, items: page.items.map((item): PickerItem => ({ id: item.id, name: item.name, detail: item.serial_number || item.sku || undefined })) }
  },
  project: async (search: string, signal: AbortSignal) => {
    const page = await readProjectPage(api, 1, 25, { search, signal })
    return { total: page.total, items: page.items.map((item): PickerItem => ({ id: item.id, name: item.name })) }
  },
}

interface SearchSelectProps {
  id: string
  source: 'equipment' | 'project'
  label: string
  value: string
  /** Name der gespeicherten Auswahl. */
  valueLabel?: string
  placeholder: string
  onChange: (id: string) => void
}

export function SearchSelect({ id, source, label, value, valueLabel, placeholder, onChange }: SearchSelectProps) {
  const [chosen, setChosen] = useState<PickerItem | null>(value ? { id: value, name: valueLabel || 'Gespeicherte Auswahl' } : null)
  return <SearchPicker id={id} label={label} placeholder={placeholder} source={['insurance', 'choices', source]} search={sources[source]}
    value={chosen?.id === value ? chosen : null} onChange={item => { setChosen(item); onChange(item?.id ?? '') }} />
}
