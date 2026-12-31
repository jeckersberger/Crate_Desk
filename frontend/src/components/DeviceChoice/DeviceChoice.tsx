import { useCallback, useState, type ReactNode } from 'react'
import { Modal } from '../Modal/Modal'
import type { ChooseDevice, ScanCandidate } from '../../services/scanResolve'
import './DeviceChoice.scss'

interface Question { candidates: ScanCandidate[]; answer: (id: string | null) => void }

/** Rückfrage, wenn ein gescannter Code zu mehreren Geräten gehört. */
export function useDeviceChoice(): { choose: ChooseDevice; dialog: ReactNode } {
  const [question, setQuestion] = useState<Question | null>(null)
  const choose = useCallback<ChooseDevice>(candidates => candidates.length < 2
    ? Promise.resolve(candidates[0]?.id ?? null)
    : new Promise(answer => setQuestion({ candidates, answer })), [])
  const close = (id: string | null) => { setQuestion(null); question?.answer(id) }
  const dialog = question && <Modal isOpen title="Welches Gerät ist es?" onClose={() => close(null)}>
    <p>Dieser Code gehört zu mehreren Geräten. Bitte wählen Sie das Gerät, das Sie in der Hand haben.</p>
    <div className="device-choice">
      {question.candidates.map(({ id, name, origin }) => <button key={id} type="button" className="device-choice__option" onClick={() => close(id)}>
        <strong>{name}</strong><span>{origin}</span>
      </button>)}
    </div>
  </Modal>
  return { choose, dialog }
}
