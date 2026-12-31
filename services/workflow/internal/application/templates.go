package application

import "github.com/jeckersberger/EquipFlow/services/workflow/internal/domain"

// WorkflowTemplate is a pre-built checklist that can be copied into a definition.
type WorkflowTemplate struct {
	Name        string                `json:"name" translate:"true"`
	Description string                `json:"description" translate:"true"`
	Steps       []domain.WorkflowStep `json:"steps"`
}

// GetDefaultTemplates returns the built-in checklists. All steps are done by people.
func GetDefaultTemplates() []WorkflowTemplate {
	return []WorkflowTemplate{
		{
			Name:        "Projektvorbereitung",
			Description: "Vom Auftrag bis zur Abfahrt: Material, Personal und Transport rechtzeitig klären.",
			Steps: []domain.WorkflowStep{
				{Name: "Auftrag und Termine prüfen", Description: "Aufbau, Veranstaltung und Abbau mit dem Kunden abstimmen."},
				{Name: "Materialliste vollständig", Description: "Verfügbarkeit prüfen; fehlendes Material zumieten."},
				{Name: "Personal eingeteilt", Description: "Zusagen der eingeplanten Crew liegen vor."},
				{Name: "Transport geplant", Description: "Fahrzeug, Fahrer und Ladezeiten stehen fest."},
				{Name: "Material gepackt und kontrolliert"},
				{Name: "Lieferschein und Unterlagen bereit"},
			},
		},
		{
			Name:        "Rücknahme und Nachbereitung",
			Description: "Nach der Veranstaltung: Material zurücknehmen, Schäden erfassen, abrechnen.",
			Steps: []domain.WorkflowStep{
				{Name: "Material zurückgenommen und gezählt"},
				{Name: "Fehlteile geklärt", Description: "Fehlmengen mit Crew und Kunde klären."},
				{Name: "Schäden erfasst", Description: "Defektes Material sperren und Reparatur anlegen."},
				{Name: "Zugemietetes Material zurückgegeben"},
				{Name: "Rechnung erstellt und versendet"},
			},
		},
		{
			Name:        "Zumietung abwickeln",
			Description: "Material bei einer Partnerfirma beschaffen und rechtzeitig zurückgeben.",
			Steps: []domain.WorkflowStep{
				{Name: "Bedarf und Zeitraum festgelegt"},
				{Name: "Partnerfirma angefragt", Description: "Anfrage selbst per Telefon oder E-Mail stellen."},
				{Name: "Preis und Zusage erhalten"},
				{Name: "Material abgeholt und geprüft"},
				{Name: "Material zurückgegeben"},
				{Name: "Eingangsrechnung geprüft"},
			},
		},
		{
			Name:        "Rechnung nach Projektabschluss",
			Description: "Leistungen prüfen, Rechnung freigeben, versenden und Zahlung verfolgen.",
			Steps: []domain.WorkflowStep{
				{Name: "Leistungen und Zusatzkosten geprüft"},
				{Name: "Rechnung freigegeben"},
				{Name: "Rechnung versendet"},
				{Name: "Zahlungseingang geprüft"},
			},
		},
		{
			Name:        "Elektroprüfung",
			Description: "Fällige Prüfungen ortsveränderlicher Geräte durchführen und dokumentieren.",
			Steps: []domain.WorkflowStep{
				{Name: "Fällige Geräte zusammengestellt"},
				{Name: "Prüfung durchgeführt"},
				{Name: "Prüfergebnisse eingetragen"},
				{Name: "Mangelhafte Geräte gesperrt"},
			},
		},
	}
}
