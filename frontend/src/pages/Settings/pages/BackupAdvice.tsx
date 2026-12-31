import { ListChecks } from 'lucide-react'

const steps = [
  ['Täglich sichern lassen', 'CrateDesk legt jede Nacht von selbst eine Sicherung auf dem Server an. Oben steht, wann es zuletzt geklappt hat.'],
  ['Kopie auf ein anderes Gerät', 'Steht der Server bei Ihnen, am einfachsten auf ein NAS im selben Netz. Bei einem gemieteten Server passt ein Online-Speicher, dessen Kopien Ihr NAS zusätzlich abholt.'],
  ['Eine Kopie außer Haus', 'Gegen Feuer, Wasser und Diebstahl sollte eine Kopie an einem anderen Ort liegen. Das kann das NAS übernehmen, wenn es die Kopien weitergibt.'],
  ['Kopien verschlüsseln und 90 Tage behalten', 'So lässt sich auch ein Fehler zurückdrehen, der erst Wochen später auffällt.'],
  ['Schlüssel getrennt aufbewahren', 'Das Kennwort der Verschlüsselung, die Datei .env und den Ordner keys in einen Passwortmanager oder auf einen USB-Stick im Schrank legen. Sie sind in keiner Sicherung enthalten.'],
  ['Zweimal im Jahr ausprobieren', 'Eine Kopie zurückholen und auf dem Server mit scripts/verify-backup.sh prüfen. Das ändert nichts an den laufenden Daten.'],
] as const

/** Kurze Anleitung, wie eine kleine Firma ihre Daten sinnvoll sichert. */
export function BackupAdvice() {
  return (
    <details className="sp-card sp-advice">
      <summary className="sp-card__title"><ListChecks size={18} aria-hidden /> So empfehlen wir es</summary>
      <ol>{steps.map(([title, text]) => <li key={title}><strong>{title}</strong><span>{text}</span></li>)}</ol>
    </details>
  )
}
