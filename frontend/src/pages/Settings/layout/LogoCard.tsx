import { useRef, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useCompanyLogo } from '../../../components/CompanyLogo/CompanyLogo'
import { ConfirmationDialog } from '../../../components/Modal/Modal'
import { companyLogo, logoKey, logoProblem } from '../../../services/companyLogo'
import { wireError } from '../../../services/moduleWire'

/** Hochladen und Entfernen des Firmenlogos; wirkt sofort und unabhängig von den Vorlagen. */
export function LogoCard() {
  const client = useQueryClient()
  const input = useRef<HTMLInputElement>(null)
  const logo = useCompanyLogo()
  const [problem, setProblem] = useState('')
  const [removing, setRemoving] = useState(false)
  const done = () => { setRemoving(false); void client.invalidateQueries({ queryKey: logoKey }) }
  const failed = (error: unknown) => { setRemoving(false); setProblem(wireError(error)) }
  const upload = useMutation({ mutationFn: companyLogo.save, onSuccess: done, onError: failed })
  const remove = useMutation({ mutationFn: companyLogo.remove, onSuccess: done, onError: failed })
  const choose = (file: File | undefined) => {
    if (!file) return
    const refused = logoProblem(file)
    setProblem(refused)
    if (!refused) upload.mutate(file)
  }
  return (
    <section className="sp-card" aria-label="Firmenlogo">
      <h3 className="sp-card__title">Firmenlogo</h3>
      {logo.url ? <img className="company-logo company-logo--settings" src={logo.url} alt="Ihr Firmenlogo" /> : <p className="layout-hint">{logo.isError ? 'Das Logo konnte nicht geladen werden.' : logo.isPending ? 'Logo wird geladen …' : 'Noch kein Logo hinterlegt.'}</p>}
      <p className="layout-hint">PNG oder JPG, höchstens 2 MB. Es erscheint auf Belegen, in der Navigation und auf der Anmeldeseite, wenn Ihre Firma dort die einzige ist. Durchsichtige Flächen werden auf Belegen weiß.</p>
      {problem && <p className="sp-msg--error" role="alert">{problem}</p>}
      <div className="layout-actions">
        <input ref={input} type="file" accept="image/png,image/jpeg" hidden aria-label="Logo auswählen" onChange={event => { choose(event.target.files?.[0]); event.target.value = '' }} />
        <button type="button" className="sp-btn sp-btn--secondary" disabled={upload.isPending} onClick={() => input.current?.click()}>{upload.isPending ? 'Wird hochgeladen …' : logo.url ? 'Anderes Logo wählen' : 'Logo hochladen'}</button>
        {logo.url && <button type="button" className="sp-btn sp-btn--danger" onClick={() => setRemoving(true)}>Logo entfernen</button>}
      </div>
      <ConfirmationDialog isOpen={removing} title="Logo entfernen" confirmLabel="Logo entfernen" danger busy={remove.isPending} onClose={() => setRemoving(false)} onConfirm={() => remove.mutate()}>
        Neue Belege erscheinen dann ohne Logo. Abgeschlossene Belege behalten es.
      </ConfirmationDialog>
    </section>
  )
}
