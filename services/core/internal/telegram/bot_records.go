package telegram

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

var recordViews = map[string]struct{ heading, empty, path string }{
	"students": {"Мои ученики", "Нет учеников с активным доступом.", "/dashboard"},
	"cards":    {"Карточки рабочего плана", "В плане пока нет карточек.", "/calendar/planner"},
	"calendar": {"Расписание на ближайшие 28 дней", "В этом периоде занятий нет.", "/calendar"},
	"homework": {"Домашние задания", "Заданий пока нет.", "/tasks"},
	"children": {"Выберите ребёнка", "Нет подтверждённых семейных связей.", "/family"},
}

var recordStatuses = map[string]string{
	"scheduled": "Запланировано", "completed": "Проведено", "cancelled": "Отменено",
	"draft": "Черновик", "assigned": "Назначено", "submitted": "На проверке", "revision": "На доработке",
	"done": "Проверено", "overdue": "Просрочено", "archived": "В архиве",
}

func recordsButton(label, section, studentID string, offset int) botButton {
	data := "menu:data:" + section + ":" + strconv.Itoa(offset)
	if studentID != "" {
		data += ":" + studentID
	}
	return botButton{Text: label, Data: data}
}

func (bot *Bot) recordsCallback(ctx context.Context, chatID int64, data string) botReply {
	section, rest, ok := strings.Cut(data, ":")
	value, studentID, _ := strings.Cut(rest, ":")
	offset, err := strconv.Atoi(value)
	if !ok || err != nil || offset < 0 || offset > 100000 || offset%domain.TelegramRecordsPageSize != 0 ||
		(studentID != "" && !platform.ValidUUID(studentID)) {
		return portalReply("Откройте раздел заново.", menuButton())
	}
	return bot.recordsReply(ctx, chatID, section, studentID, offset)
}

func (bot *Bot) recordsReply(ctx context.Context, chatID int64, section, studentID string, offset int) botReply {
	view, ok := recordViews[section]
	if !ok {
		return portalReply("Откройте раздел заново.", menuButton())
	}
	query := url.Values{"section": {section}, "offset": {strconv.Itoa(offset)}}
	if studentID != "" {
		query.Set("student_id", studentID)
	}
	var page domain.TelegramRecords
	err := bot.site.request(ctx, chatID, http.MethodGet, "/portal/records?"+query.Encode(), nil, &page, "")
	if err != nil {
		if errors.Is(err, botStatusError(http.StatusNotFound)) {
			return portalReply("Раздел недоступен. Проверьте привязку аккаунта и подтверждённые связи в меню.", menuButton())
		}
		return portalReply(botSiteError(err), menuButton())
	}
	zone, err := time.LoadLocation(page.Timezone)
	if err != nil {
		zone = time.UTC
	}
	heading := view.heading
	sitePath := view.path
	if studentID != "" {
		heading += " · " + recordText(page.Student, 80)
		sitePath = familyRecordsPath(section, studentID, "")
	}
	lines := []string{heading, ""}
	var rows [][]botButton
	if len(page.Items) == 0 {
		lines = append(lines, view.empty)
	}
	for _, item := range page.Items {
		if !platform.ValidUUID(item.ID) {
			continue
		}
		name := recordText(item.Name, 78)
		if section == "children" {
			lines = append(lines, "• "+name)
			rows = append(rows, []botButton{recordsButton(recordText(item.Name, 42), "calendar", item.ID, 0)})
			continue
		}
		text := "• " + name
		if item.Details != "" {
			text += " · " + recordText(item.Details, 48)
		}
		if item.At != nil {
			text += " · " + item.At.In(zone).Format("02.01.2006 15:04")
		}
		if status := recordStatuses[item.Status]; status != "" {
			text += " · " + status
		}
		lines = append(lines, text)
		if href := recordPath(section, studentID, item, zone); href != "" {
			rows = append(rows, []botButton{{Text: recordText(item.Name, 42), URL: bot.publicURL + href}})
		}
	}
	var pagination []botButton
	if offset > 0 {
		pagination = append(pagination, recordsButton("Назад", section, studentID, offset-domain.TelegramRecordsPageSize))
	}
	pagination = append(pagination, recordsButton("Обновить", section, studentID, offset))
	if page.NextOffset != nil {
		pagination = append(pagination, recordsButton("Дальше", section, studentID, *page.NextOffset))
	}
	rows = append(rows, pagination)
	if studentID != "" {
		other, label := "homework", "Домашние задания"
		if section == "homework" {
			other, label = "calendar", "Расписание"
		}
		rows = append(rows, []botButton{recordsButton(label, other, studentID, 0), recordsButton("Список детей", "children", "", 0)})
	}
	rows = append(rows, []botButton{{Text: "Открыть на сайте", URL: bot.publicURL + sitePath}}, menuButton())
	return portalReply(strings.Join(lines, "\n"), rows...)
}

func recordText(value string, limit int) string {
	runes := []rune(strings.Join(strings.Fields(value), " "))
	if len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return string(runes)
}

func recordPath(section, studentID string, item domain.TelegramRecord, zone *time.Location) string {
	if studentID != "" {
		return familyRecordsPath(section, studentID, item.ID)
	}
	switch section {
	case "homework":
		return "/tasks/" + item.ID
	case "calendar":
		if item.At != nil {
			return fmt.Sprintf("/calendar?view=day&date=%s&lesson=%s", item.At.In(zone).Format("2006-01-02"), item.ID)
		}
	}
	return ""
}

func familyRecordsPath(section, studentID, itemID string) string {
	view, key := "lessons", "lesson"
	if section == "homework" {
		view, key = "assignments", "assignment"
	}
	query := url.Values{"view": {view}}
	if itemID != "" {
		query.Set(key, itemID)
	}
	return "/family/" + studentID + "?" + query.Encode()
}
