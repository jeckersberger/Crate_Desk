import LegalPage, { CompanyAddress, LegalSection, OwnText } from './LegalPage'

const RIGHTS = [
  ['Auskunft (Art. 15 DSGVO)', 'welche Daten wir über Sie gespeichert haben.'],
  ['Berichtigung (Art. 16 DSGVO)', 'falscher oder unvollständiger Daten.'],
  ['Löschung (Art. 17 DSGVO)', 'sofern keine gesetzlichen Aufbewahrungspflichten entgegenstehen.'],
  ['Einschränkung der Verarbeitung (Art. 18 DSGVO)', 'zum Beispiel, solange die Richtigkeit geprüft wird.'],
  ['Datenübertragbarkeit (Art. 20 DSGVO)', 'in einem gängigen, maschinenlesbaren Format.'],
  ['Widerspruch (Art. 21 DSGVO)', 'gegen Verarbeitungen, die auf berechtigten Interessen beruhen.'],
  ['Beschwerde (Art. 77 DSGVO)', 'bei einer Datenschutz-Aufsichtsbehörde.'],
]

export default function DatenschutzPage() {
  return (
    <LegalPage title="Datenschutzerklärung" other={{ to: '/impressum', label: 'Impressum' }}>
      {company => <>
        <LegalSection title="1. Verantwortlich"><CompanyAddress company={company} contact /></LegalSection>

        <LegalSection title="2. Welche Daten verarbeitet werden">
          <h3>Benutzerkonten</h3>
          <p>Name, E-Mail-Adresse, Rolle und das Passwort. Das Passwort wird nur als nicht umkehrbarer Prüfwert (Argon2id) gespeichert. Zu jeder Anmeldung speichern wir Zeitpunkt, IP-Adresse und Browser, um Missbrauch zu erkennen. Wichtige Änderungen werden mit Zeitpunkt und Konto protokolliert.</p>
          <h3>Kunden und Ansprechpartner</h3>
          <p>Name, Anschrift, Kontaktdaten, Angebote, Aufträge, Rechnungen und Zahlungen.</p>
          <h3>Bestellungen im Webshop</h3>
          <p>Wer im Webshop anfragt oder bestellt, gibt Name, Firma, Anschrift, E-Mail-Adresse, Telefonnummer, Zeitraum, gewünschte Artikel und auf Wunsch eine Bemerkung an. Ein Kundenkonto entsteht dabei nicht. Die IP-Adresse wird kurzzeitig gezählt, um massenhafte Anfragen abzuwehren; an der Bestellung wird sie nicht gespeichert.</p>
          <p>Berechnet der Shop die Lieferkosten nach Entfernung, sendet unser Server Postleitzahl und Ort der Lieferung an den Routendienst openrouteservice (HeiGIT, Heidelberg). Name, Straße und IP-Adresse gehen nicht mit.</p>
          <h3>Personal und Crew</h3>
          <p>Name, Kontaktdaten, Qualifikationen, Einsätze und erfasste Zeiten.</p>
        </LegalSection>

        <LegalSection title="3. Zwecke und Rechtsgrundlagen">
          <ul>
            <li><strong>Vertrag (Art. 6 Abs. 1 lit. b DSGVO):</strong> Anfragen und Bestellungen, Angebote, Aufträge, Vermietung und Einsatzplanung.</li>
            <li><strong>Gesetzliche Pflichten (Art. 6 Abs. 1 lit. c DSGVO):</strong> Aufbewahrung von Rechnungen und Buchungsunterlagen nach § 147 AO und § 257 HGB.</li>
            <li><strong>Berechtigte Interessen (Art. 6 Abs. 1 lit. f DSGVO):</strong> sicherer Betrieb der Anwendung, zum Beispiel die Abwehr von Angriffen auf die Anmeldung.</li>
          </ul>
        </LegalSection>

        <LegalSection title="4. Hosting und Empfänger">
          {company.hosting ? <OwnText text={company.hosting} /> : <p>Wir betreiben diese Anwendung selbst.</p>}
        </LegalSection>

        <LegalSection title="5. Speicherung im Browser">
          <p>Die Anwendung speichert im Browser nur, was für den Betrieb nötig ist: die Anmeldung, die Firmenkennung, Ihre Anzeigeeinstellungen und Daten für die Arbeit ohne Netz. Im Webshop sind es der Warenkorb und der gewählte Zeitraum. Eine Einwilligung ist dafür nicht erforderlich (§ 25 Abs. 2 TDDDG). Es gibt keine Werbung, keine Reichweitenmessung und keine Dienste fremder Anbieter auf diesen Seiten.</p>
        </LegalSection>

        <LegalSection title="6. Speicherdauer">
          <p>Daten werden gelöscht, sobald sie nicht mehr gebraucht werden und keine gesetzliche Aufbewahrungsfrist mehr läuft. Rechnungen und Buchungsunterlagen müssen über mehrere Jahre unverändert aufbewahrt werden. Aus abgelehnten und zurückgezogenen Bestellungen im Webshop werden Name und Kontaktdaten nach einer festgelegten Frist automatisch entfernt.</p>
        </LegalSection>

        <LegalSection title="7. Ihre Rechte">
          <p>Sie haben das Recht auf:</p>
          <ul>{RIGHTS.map(([name, text]) => <li key={name}><strong>{name}:</strong> {text}</li>)}</ul>
          <p>Eine Nachricht an die oben genannten Kontaktdaten genügt.</p>
        </LegalSection>

        {company.privacy_extra && <LegalSection title="8. Weitere Hinweise"><OwnText text={company.privacy_extra} /></LegalSection>}
      </>}
    </LegalPage>
  )
}
