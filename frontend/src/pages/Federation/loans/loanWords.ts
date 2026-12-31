// Geräte und Personal laufen gleich ab, heißen aber anders.

const goods = {
  title: 'Leihe', lent: (partner: string) => `Verleih an ${partner}`, borrowed: (partner: string) => `Leihe von ${partner}`, tab: 'equipment',
  proposal: 'Vorschlag des Verleihers', answer: 'Nachricht des Verleihers: ', toLender: 'Nachricht an den Verleiher', withdrawn: 'Sie haben die Leihe zurückgezogen.',
  item: 'Gerät', unitPrice: 'Preis je Stück', unitPriceInput: 'Preis je Stück netto (€)',
  pricePer: 'Der Preis gilt je Stück für den ganzen Zeitraum. Der Partner muss den Vorschlag erst annehmen.',
  zero: 'Menge 0 nimmt ein Gerät heraus. Weitere Geräte fragen Sie bitte als neue Leihe an.',
  nothingLeft: 'Es bleibt kein Gerät übrig. Dafür gibt es „Ablehnen“ oder „Zurückziehen“.',
  offered: 'Der Verleiher schlägt etwas anderes vor. Erst wenn Sie annehmen und er danach zusagt, ist die Leihe verbindlich.',
  confirmNew: 'Mit der Zusage entstehen Angebot, Projekt und Reservierungen. Ausgabe und Rücknahme buchen Sie dann wie gewohnt im Projekt oder mit dem Scanner.',
  confirmChange: 'Passen Sie zuerst die Geräte im Projekt an, wenn sich Mengen ändern. „Zusagen“ prüft das und verschiebt den Zeitraum.',
  unused: 'Der Partner braucht die Geräte nicht mehr. Bei Ihnen sind sie noch reserviert.', leftover: 'Geräte aus einem früheren Versuch sind noch reserviert.',
  releaseHint: '„Reservierung aufheben“ storniert Projekt und Angebot und gibt die Geräte frei.', release: 'Reservierung aufheben',
  end: 'Leihe beenden', cutOff: (partner: string) => `Die Verbindung zu ${partner} besteht nicht mehr. Klären Sie die Leihe bitte direkt mit der Firma. „Leihe beenden“ nimmt die Leihgeräte aus Ihrem Bestand.`,
}
const people: typeof goods = {
  title: 'Personalanfrage', lent: partner => `Personal für ${partner}`, borrowed: partner => `Personal von ${partner}`, tab: 'crew',
  proposal: 'Vorschlag des Partners', answer: 'Nachricht des Partners: ', toLender: 'Nachricht an den Partner', withdrawn: 'Sie haben die Anfrage zurückgezogen.',
  item: 'Tätigkeit', unitPrice: 'Preis je Person', unitPriceInput: 'Preis je Person netto (€)',
  pricePer: 'Der Preis gilt je Person für den ganzen Einsatz. Der Partner muss den Vorschlag erst annehmen.',
  zero: 'Anzahl 0 nimmt eine Tätigkeit heraus. Weitere Tätigkeiten fragen Sie bitte neu an.',
  nothingLeft: 'Es bleibt niemand übrig. Dafür gibt es „Ablehnen“ oder „Zurückziehen“.',
  offered: 'Der Partner schlägt etwas anderes vor. Erst wenn Sie annehmen und er danach zusagt, ist der Einsatz verbindlich.',
  confirmNew: 'Mit der Zusage entstehen Angebot und Projekt. Eingeteilte Personen bekommen den Einsatz und eine Aufgabe mit Zeit und Ort. Einteilen können Sie auch später.',
  confirmChange: '„Zusagen“ verschiebt Projekt, Einsätze und Aufgaben und prüft, ob alle Eingeteilten dann Zeit haben.',
  unused: 'Der Partner braucht das Personal nicht mehr. Projekt und Einteilung bestehen bei Ihnen noch.', leftover: 'Projekt und Einteilung aus einem früheren Versuch bestehen noch.',
  releaseHint: '„Einteilung aufheben“ storniert Projekt und Angebot und sagt die Einsätze ab.', release: 'Einteilung aufheben',
  end: 'Anfrage beenden', cutOff: partner => `Die Verbindung zu ${partner} besteht nicht mehr. Klären Sie den Einsatz bitte direkt mit der Firma.`,
}
export const loanWords = (staff: boolean) => staff ? people : goods
