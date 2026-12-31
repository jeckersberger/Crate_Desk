package application

import (
	"context"
	"fmt"

	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

// OverdueTasks stellt je Person und Tag einen Hinweis über alle überfälligen Aufgaben
// zusammen. Heute fällige Aufgaben meldet der TaskReminder einzeln.
func OverdueTasks(source domain.OverdueTaskSource) notify.Daily {
	return func(ctx context.Context, day string) ([]notify.Message, error) {
		people, err := source.OverduePerPerson(ctx, day)
		if err != nil {
			return nil, err
		}
		messages := make([]notify.Message, 0, len(people))
		for _, person := range people {
			title := fmt.Sprintf("%d Aufgaben sind überfällig", len(person.Titles))
			if len(person.Titles) == 1 {
				title = "1 Aufgabe ist überfällig"
			}
			messages = append(messages, notify.Message{ID: notify.ID("task_overdue", person.TenantID.String(), person.UserID.String(), day),
				TenantID: person.TenantID, UserID: &person.UserID, Type: "task_due", Title: title, Text: notify.List(person.Titles, 5), ReferenceType: "project_task"})
		}
		return messages, nil
	}
}
