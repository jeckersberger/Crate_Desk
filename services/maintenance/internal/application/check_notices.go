package application

import (
	"context"
	"fmt"
	"strings"

	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

// CheckNotices meldet fällige Prüfungen, höchstens einmal je Firma und Tag. Auf
// kommende Prüfungen weist nur der Tag hin, an dem eine davon neu in den Vorlauf rückt.
func CheckNotices(repo domain.CheckNoticeRepository) notify.Daily {
	return func(ctx context.Context, day string) ([]notify.Message, error) {
		companies, err := repo.ChecksDue(ctx, day)
		if err != nil {
			return nil, err
		}
		var messages []notify.Message
		for _, due := range companies {
			title, text := checkText(due)
			if title == "" {
				continue
			}
			messages = append(messages, notify.Message{ID: notify.ID("checks_due", due.TenantID.String(), day), TenantID: due.TenantID,
				Type: "checks_due", Title: title, Text: text, ReferenceType: "maintenance"})
		}
		return messages, nil
	}
}

func checkText(due domain.ChecksDue) (title, text string) {
	soon := fmt.Sprintf("In den nächsten %d Tagen: %s.", domain.ChecksDueSoon, count(due.Soon, "Prüfung", "Prüfungen"))
	total := due.EChecks + due.Plans
	if total == 0 {
		if due.Reached == 0 {
			return "", ""
		}
		return "Prüfungen stehen bald an", soon
	}
	title = fmt.Sprintf("%d Prüfungen sind fällig", total)
	if total == 1 {
		title = "1 Prüfung ist fällig"
	}
	var parts []string
	if due.EChecks > 0 {
		parts = append(parts, count(due.EChecks, "E-Check", "E-Checks"))
	}
	if due.Plans > 0 {
		parts = append(parts, count(due.Plans, "Wartungsplan", "Wartungspläne"))
	}
	text = strings.Join(parts, " und ") + " heute fällig oder überfällig."
	if due.Soon > 0 {
		text += " " + soon
	}
	return title, text
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
