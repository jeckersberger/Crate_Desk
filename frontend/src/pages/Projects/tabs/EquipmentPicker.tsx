import { SearchPicker, type PickerItem } from '../../../components/SearchPicker/SearchPicker'
import { EquipmentThumb } from '../../../components/Photos/EquipmentThumb'
import { equipmentChoiceLimit, projectRental } from '../../../services/projectRental'

interface Choice extends PickerItem { typeId?: string }

const findEquipment = async (term: string) => {
  const choices = await projectRental.choices(term)
  return {
    // Eine volle Seite kann weitere Treffer verbergen.
    total: choices.length < equipmentChoiceLimit ? choices.length : choices.length + 1,
    items: choices.map((choice): Choice => ({
      id: choice.id, name: choice.name, typeId: choice.equipment_type_id, detail: [choice.sku, choice.quantity_available !== undefined && `aktuell ${choice.quantity_available} im Lager`].filter(Boolean).join(' · '),
    })),
  }
}

export function EquipmentPicker({ id, label, value, onChange }: { id: string; label: string; value: PickerItem | null; onChange: (item: PickerItem | null) => void }) {
  return <SearchPicker<Choice> picture={item => <EquipmentThumb equipmentId={item.id} typeId={item.typeId} />} id={id} label={label} value={value} onChange={onChange} source={['rental-equipment']} search={findEquipment} placeholder="Name oder Nummer eingeben" required />
}
