import { useState } from 'react'
import { Check, Copy, Download } from 'lucide-react'
import { saveText } from '../../services/download'
import './TwoFactor.scss'

interface Props {
  codes: string[]
  doneLabel: string
  doneClass: string
  onDone: () => void
}

/** Zeigt neue Wiederherstellungscodes. Der Server kennt danach nur noch ihre Prüfsummen. */
export default function RecoveryCodes({ codes, doneLabel, doneClass, onDone }: Props) {
  const [copied, setCopied] = useState('')
  const [saved, setSaved] = useState(false)
  const copy = () => navigator.clipboard.writeText(codes.join('\n')).then(
    () => setCopied('Codes kopiert.'),
    () => setCopied('Kopieren ist hier nicht möglich. Bitte die Codes herunterladen oder abschreiben.'),
  )
  const download = () => saveText('CrateDesk-Wiederherstellungscodes.txt', [
    'CrateDesk – Wiederherstellungscodes', `Erzeugt am ${new Date().toLocaleString('de-DE')}`, '',
    ...codes, '', 'Jeder Code gilt einmal und ersetzt den Code aus der App.', 'Bitte nicht zusammen mit dem Passwort aufbewahren.',
  ].join('\r\n'))
  return (
    <div className="two-factor">
      <p><strong>Bitte jetzt aufbewahren.</strong> Mit einem dieser Codes melden Sie sich an, wenn das Handy fehlt. Jeder gilt einmal. Sie werden nur dieses eine Mal angezeigt.</p>
      <ul className="two-factor__codes" aria-label="Wiederherstellungscodes">{codes.map(code => <li key={code}>{code}</li>)}</ul>
      <div className="two-factor__actions">
        <button type="button" className="two-factor__tool" onClick={() => void copy()}>{copied === 'Codes kopiert.' ? <Check size={16} /> : <Copy size={16} />} Kopieren</button>
        <button type="button" className="two-factor__tool" onClick={download}><Download size={16} /> Als Datei speichern</button>
      </div>
      {copied && <p className="two-factor__small" role="status">{copied}</p>}
      <label className="two-factor__check"><input type="checkbox" checked={saved} onChange={event => setSaved(event.target.checked)} /> Ich habe die Codes sicher aufbewahrt.</label>
      <button type="button" className={doneClass} disabled={!saved} onClick={onDone}>{doneLabel}</button>
    </div>
  )
}
