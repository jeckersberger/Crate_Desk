package domain

// mailCodeTexts translates the stable codes of the IMAP and SMTP clients.
// Raw server replies are never shown or stored: they may contain private data.
var mailCodeTexts = map[string]string{
	"login_ok":              "Verbindung und Anmeldung erfolgreich.",
	"accepted_by_smtp":      "Vom Mailserver angenommen.",
	"address_blocked":       "Diese Server-Adresse liegt in einem internen Netz und ist gesperrt.",
	"connect_failed":        "Der Server ist nicht erreichbar. Bitte Adresse und Port prüfen.",
	"tls_failed":            "Die verschlüsselte Verbindung ist fehlgeschlagen. Bitte Verschlüsselung, Port und Zertifikat prüfen.",
	"tls_required":          "Der Server bietet keine Verschlüsselung per STARTTLS an.",
	"greeting_failed":       "Der Server hat nicht wie ein Mailserver geantwortet. Bitte Port und Verschlüsselung prüfen.",
	"authentication_failed": "Die Anmeldung wurde abgelehnt. Bitte Benutzername und Passwort prüfen.",
	"inbox_unavailable":     "Der Posteingang konnte nicht geöffnet werden.",
	"connection_lost":       "Die Verbindung wurde unterbrochen.",
	"password_unavailable":  "Das gespeicherte Passwort ist nicht lesbar. Bitte neu eingeben.",
	"invalid_configuration": "Die Einstellungen des Postfachs sind ungültig.",
	"invalid_message":       "Die Nachricht enthält ungültige Angaben.",
	"sender_rejected":       "Der Mailserver hat die Absenderadresse abgelehnt.",
	"recipient_rejected":    "Der Mailserver hat mindestens einen Empfänger abgelehnt. Die E-Mail wurde an niemanden gesendet.",
	"data_rejected":         "Der Mailserver hat die Übertragung abgelehnt.",
	"message_rejected":      "Der Mailserver hat die Nachricht abgelehnt.",
	"acceptance_unknown":    "Die Verbindung brach während der Übertragung ab. Ob die E-Mail angenommen wurde, ist unbekannt.",
	"interrupted":           "Der Versand wurde unterbrochen. Ob die E-Mail angenommen wurde, ist unbekannt.",
	"internal_error":        "Interner Fehler. Bitte später erneut versuchen.",
}

// MailCodeText returns a German explanation for a stored code.
func MailCodeText(code string) string {
	if code == "" {
		return ""
	}
	if text, ok := mailCodeTexts[code]; ok {
		return text
	}
	return mailCodeTexts["internal_error"]
}
