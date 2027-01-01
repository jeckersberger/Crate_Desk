import { useEffect, useId, useLayoutEffect, useRef } from 'react'
import './Modal.scss'

interface ModalProps {
  isOpen: boolean
  onClose: () => void
  title?: string
  children: React.ReactNode
  footer?: React.ReactNode
  size?: 'sm' | 'md' | 'lg' | 'xl'
}

export function Modal({ isOpen, onClose, title, children, footer, size = 'md' }: ModalProps) {
  const titleId = useId()
  const dialog = useRef<HTMLDivElement>(null)
  const closeButton = useRef<HTMLButtonElement>(null)
  // Sofort und nicht erst im nächsten Bild: Wer gleich lostippt, darf den Cursor nicht wieder verlieren.
  useLayoutEffect(() => {
    if (isOpen && !dialog.current?.contains(document.activeElement)) closeButton.current?.focus()
  }, [isOpen])
  useEffect(() => {
    if (isOpen) {
      document.body.style.overflow = 'hidden'
    } else {
      document.body.style.overflow = 'unset'
    }
    return () => {
      document.body.style.overflow = 'unset'
    }
  }, [isOpen])

  useEffect(() => {
    if (!isOpen) return
    const closeOnEscape = (event: KeyboardEvent) => { if (event.key === 'Escape') onClose() }
    window.addEventListener('keydown', closeOnEscape)
    return () => window.removeEventListener('keydown', closeOnEscape)
  }, [isOpen, onClose])

  if (!isOpen) return null

  return (
    <div className="modal-backdrop" onClick={onClose}>
      <div
        ref={dialog}
        className={`modal modal--${size}`}
        onClick={(e) => e.stopPropagation()}
        role="dialog"
        aria-modal="true"
        aria-labelledby={title ? titleId : undefined}
      >
        {title && (
          <div className="modal__header">
            <h2 className="modal__title" id={titleId}>{title}</h2>
            <button
              ref={closeButton}
              className="modal__close"
              onClick={onClose}
              aria-label="Dialog schließen"
            >
              ✕
            </button>
          </div>
        )}

        <div className="modal__content">{children}</div>

        {footer && <div className="modal__footer">{footer}</div>}
      </div>
    </div>
  )
}

interface ConfirmationDialogProps {
  isOpen: boolean
  title: string
  children: React.ReactNode
  confirmLabel: string
  onConfirm: () => void
  onClose: () => void
  busy?: boolean
  /** Pflichtangaben fehlen noch; Abbrechen bleibt möglich. */
  incomplete?: boolean
  danger?: boolean
}

export function ConfirmationDialog({ isOpen, title, children, confirmLabel, onConfirm, onClose, busy = false, incomplete = false, danger = false }: ConfirmationDialogProps) {
  return (
    <Modal
      isOpen={isOpen}
      onClose={busy ? () => undefined : onClose}
      title={title}
      size="sm"
      footer={(
        <>
          <button className="btn btn--secondary" onClick={onClose} disabled={busy}>Abbrechen</button>
          <button className={`btn ${danger ? 'btn--danger' : 'btn--primary'}`} onClick={onConfirm} disabled={busy || incomplete}>
            {busy ? 'Wird ausgeführt...' : confirmLabel}
          </button>
        </>
      )}
    >
      <div className="modal__confirmation">{children}</div>
    </Modal>
  )
}
