import { Modal } from '../../../components/Modal/Modal'
import { toast } from '../../../utils/toasts'
import { OwnProfileForm } from './OwnProfileForm'
import { ProfileGate } from './ProfileGate'

export function ProfileDialog({ onClose }: { onClose: () => void }) {
  return (
    <Modal isOpen onClose={onClose} title="Eigene Angaben">
      <ProfileGate onClose={onClose}>{profile => <OwnProfileForm profile={profile} submitLabel="Speichern" onCancel={onClose} onSaved={() => { toast.success('Eigene Angaben gespeichert'); onClose() }} />}</ProfileGate>
    </Modal>
  )
}
