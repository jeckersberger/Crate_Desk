package application

import "errors"

// CopyError ist der Grund, warum der zweite Speicherort nicht funktioniert. Gespeichert
// wird nur der Code; den Text dazu bekommt der Administrator in seiner Sprache.
type CopyError string

const (
	CopyInvalid         CopyError = "INVALID"
	CopyWeakPassphrase  CopyError = "WEAK_PASSPHRASE"
	CopyPasswordNeeded  CopyError = "PASSWORD_NEEDED"
	CopyBadAddress      CopyError = "BAD_ADDRESS"
	CopyUnreachable     CopyError = "UNREACHABLE"
	CopyRedirected      CopyError = "REDIRECTED"
	CopyLogin           CopyError = "LOGIN"
	CopyMissing         CopyError = "MISSING"
	CopyFull            CopyError = "FULL"
	CopyRejected        CopyError = "REJECTED"
	CopyNotMounted      CopyError = "NOT_MOUNTED"
	CopyNotWritable     CopyError = "NOT_WRITABLE"
	CopyIncomplete      CopyError = "INCOMPLETE"
	CopyWrongPassphrase CopyError = "WRONG_PASSPHRASE"
	CopyCertificateCode CopyError = "CERTIFICATE"
	CopyUnknown         CopyError = "UNKNOWN"
)

var copyMessages = map[CopyError]string{
	CopyInvalid:         "Die Angaben zum zweiten Speicherort sind ungültig.",
	CopyWeakPassphrase:  "Das Kennwort für die Verschlüsselung braucht mindestens 12 Zeichen.",
	CopyPasswordNeeded:  "Nach einer Änderung an Adresse oder Benutzername bitte das Kennwort neu eingeben.",
	CopyBadAddress:      "Die Adresse ist ungültig. Sie beginnt mit https:// oder http://.",
	CopyUnreachable:     "Der Speicherort ist nicht erreichbar. Bitte Adresse und Netzwerk prüfen.",
	CopyRedirected:      "Die Adresse leitet auf eine andere weiter. Bitte die endgültige Adresse eintragen, meist mit https://.",
	CopyLogin:           "Der Speicherort lehnt Benutzername oder Kennwort ab.",
	CopyMissing:         "Der Ordner wurde am Speicherort nicht gefunden.",
	CopyFull:            "Am zweiten Speicherort ist kein Platz mehr.",
	CopyRejected:        "Der Speicherort nimmt die Datei nicht an. Bitte prüfen, ob die Adresse zu einem WebDAV-Ordner gehört.",
	CopyNotMounted:      "Der Ordner für Kopien ist nicht eingebunden. Bitte prüfen, ob das NAS läuft, und CrateDesk danach neu starten.",
	CopyNotWritable:     "In den Ordner für Kopien kann nicht geschrieben werden.",
	CopyIncomplete:      "Die Kopie kam nicht vollständig an.",
	CopyWrongPassphrase: "Die Kopie lässt sich mit dem eingetragenen Kennwort nicht entschlüsseln oder ist beschädigt.",
	CopyCertificateCode: "Das Zertifikat des Speicherorts ist nicht öffentlich beglaubigt.",
	CopyUnknown:         "Die Sicherung konnte nicht kopiert werden.",
}

func (e CopyError) Error() string { return "backup copy: " + string(e) }

// Message ist der deutsche Text für die Oberfläche.
func (e CopyError) Message() string {
	if message, ok := copyMessages[e]; ok {
		return message
	}
	return copyMessages[CopyUnknown]
}

// CopyCertificateError nennt den Fingerabdruck, dem der Administrator vertrauen kann.
type CopyCertificateError struct{ Fingerprint string }

func (e CopyCertificateError) Error() string { return "backup copy: untrusted certificate" }

// CopyCode ordnet jeden Fehler einem Code zu.
func CopyCode(err error) CopyError {
	var certificate CopyCertificateError
	if errors.As(err, &certificate) {
		return CopyCertificateCode
	}
	var known CopyError
	if errors.As(err, &known) {
		return known
	}
	return CopyUnknown
}
