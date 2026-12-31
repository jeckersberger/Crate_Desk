package application

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

func defaultStyle() domain.LayoutStyle {
	return domain.LayoutStyle{
		LogoPosition: "right", LogoWidth: 50, AccentColor: "#005AAA", Font: fontDejaVu, FontSize: 9.5, Window: "B",
		TableHeader: "filled", RowLines: true,
		Blocks: map[string]string{
			domain.BlockCompany: domain.SlotFooter1, domain.BlockDocument: domain.SlotInfo, domain.BlockTax: domain.SlotFooter3,
			domain.BlockRegister: domain.SlotFooter3, domain.BlockBank: domain.SlotFooter2, domain.BlockTaxNote: domain.SlotBelowTotals,
		},
		Footer: []string{},
	}
}

func column(key string, width int, visible bool) domain.LayoutColumn {
	return domain.LayoutColumn{Key: key, Label: columnLabels[key], Width: width, Visible: visible}
}

func defaultColumns(kind string) []domain.LayoutColumn {
	switch {
	case !itemized(kind):
		return []domain.LayoutColumn{}
	case kind == domain.LayoutDeliveryNote:
		return []domain.LayoutColumn{column(colPosition, 7, true), column(colDescription, 43, true), column(colSerial, 22, true), column(colQuantity, 9, true), column(colNote, 19, true)}
	case kind == domain.LayoutReturnNote:
		issued := column(colQuantity, 13, true)
		issued.Label = "Ausgegeben"
		return []domain.LayoutColumn{column(colPosition, 7, true), column(colDescription, 34, true), column(colSerial, 18, true), issued,
			column(colReturned, 9, true), column(colDamaged, 9, true), column(colOpen, 8, true), column(colNote, 15, false)}
	default:
		return []domain.LayoutColumn{column(colPosition, 6, true), column(colQuantity, 11, true), column(colUnit, 10, false), column(colDescription, 53, true), column(colDuration, 11, false),
			column(colUnitPrice, 15, true), column(colDiscount, 8, false), column(colVat, 7, false), column(colTotal, 15, true)}
	}
}

func defaultContent(kind string) domain.LayoutContent {
	content := domain.LayoutContent{Columns: defaultColumns(kind), Options: map[string]bool{}, Texts: []domain.LayoutText{}, Contact: domain.LayoutContact{Mode: "author"}}
	for _, key := range optionKeys(kind) {
		switch key {
		case optSenderLine, optPageNumbers, optFoldingMarks, optItemDetails, optPaymentTerms, optContactPerson, optCover, optCategories, optContents, optWeight:
			content.Options[key] = true
		case optSignature:
			content.Options[key] = kind == domain.LayoutDeliveryNote || kind == domain.LayoutReturnNote || kind == domain.LayoutQuote || kind == domain.LayoutDeposit
		case optProject, optRentalPeriod:
			content.Options[key] = kind != domain.LayoutDunning
		case optDeliveryAddress:
			content.Options[key] = !invoiceLike(kind) && itemized(kind)
		default:
			content.Options[key] = false
		}
	}
	switch kind {
	case domain.LayoutOrderConfirmation:
		content.Intro = "Vielen Dank für Ihren Auftrag. Wir bestätigen Ihnen folgende Leistungen:"
		content.Closing = "Wir freuen uns auf die Zusammenarbeit."
	case domain.LayoutDeliveryNote:
		content.Intro = "Folgende Geräte übergeben wir Ihnen leihweise:"
		content.Closing = "Bitte prüfen Sie die Lieferung bei der Übergabe auf Vollständigkeit und sichtbare Schäden."
	case domain.LayoutReturnNote:
		content.Intro = "Stand der Rückgabe zum Zeitpunkt der Erstellung:"
	}
	return content
}

func defaultSettings() domain.LayoutSettings {
	settings := domain.LayoutSettings{Style: defaultStyle(), Documents: map[string]domain.LayoutDocument{}}
	for _, kind := range domain.LayoutTypes {
		settings.Documents[kind] = domain.LayoutDocument{Content: defaultContent(kind)}
	}
	return settings
}

// readSettings ergänzt, was ein älterer Stand noch nicht kannte.
func readSettings(raw json.RawMessage) (domain.LayoutSettings, error) {
	settings := domain.LayoutSettings{}
	if err := json.Unmarshal(raw, &settings); err != nil {
		return settings, fmt.Errorf("decode layout settings: %w", err)
	}
	defaults := defaultSettings()
	if settings.Documents == nil {
		settings.Documents = map[string]domain.LayoutDocument{}
	}
	completeBlocks(&settings.Style)
	for _, kind := range domain.LayoutTypes {
		document, ok := settings.Documents[kind]
		if !ok {
			settings.Documents[kind] = defaults.Documents[kind]
			continue
		}
		if document.Style != nil {
			completeBlocks(document.Style)
		}
		if document.Content.Options == nil {
			document.Content.Options = map[string]bool{}
		}
		for key, value := range defaults.Documents[kind].Content.Options {
			if _, known := document.Content.Options[key]; !known {
				document.Content.Options[key] = value
			}
		}
		if priced(kind) {
			document.Content.Columns = withDuration(document.Content.Columns)
		}
		settings.Documents[kind] = document
	}
	return settings, nil
}

// withDuration ergänzt die Spalte „Dauer“ in Vorlagen, die sie noch nicht kannten. Ohne die
// Spalte steht eine abweichende Dauer unter dem Artikel.
func withDuration(columns []domain.LayoutColumn) []domain.LayoutColumn {
	at := 0
	for i, entry := range columns {
		switch entry.Key {
		case colDuration:
			return columns
		case colQuantity, colUnit:
			at = i + 1
		}
	}
	return slices.Insert(slices.Clone(columns), at, column(colDuration, 11, false))
}

func completeBlocks(style *domain.LayoutStyle) {
	if style.Blocks == nil {
		style.Blocks = map[string]string{}
	}
	for block, slot := range defaultStyle().Blocks {
		if style.Blocks[block] == "" {
			style.Blocks[block] = slot
		}
	}
}

// resolveLayout liefert Aussehen und Inhalt einer Belegart.
func resolveLayout(settings domain.LayoutSettings, kind string) (domain.LayoutStyle, domain.LayoutContent) {
	document := settings.Documents[kind]
	if document.Style != nil {
		return *document.Style, document.Content
	}
	return settings.Style, document.Content
}
