package telegram

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

const botPageSize = 25

var botInvitationPath = regexp.MustCompile(`^/invite/[A-Za-z0-9_-]{32,128}$`)

type botReply struct {
	text      string
	shareable bool
	buttons   [][]botButton
}

func protectedReply(text string) botReply { return botReply{text: text} }

func (bot *Bot) command(ctx context.Context, chatID, updateID int64, command, input string) botReply {
	if command == "/apply" {
		return protectedReply(bot.submitApplication(ctx, chatID, updateID, input))
	}
	if bot.learning == nil && chatID != bot.ownerChatID {
		return protectedReply(bot.applicationHelp())
	}
	switch command {
	case "/students":
		return protectedReply(bot.students(ctx, chatID, input))
	case "/cards":
		return protectedReply(bot.cards(ctx, chatID, input))
	case "/addstudent":
		return protectedReply(bot.addStudent(ctx, chatID, updateID, input))
	case "/invite":
		return bot.inviteStudent(ctx, chatID, updateID, input)
	case "/applications":
		return protectedReply(bot.applications(ctx, chatID, input))
	case "/application":
		if !bot.applicationAccess.AllowsChanges() {
			return protectedReply(bot.applicationCabinet())
		}
		fields := strings.Fields(input)
		if len(fields) != 2 {
			return protectedReply("Формат команды\n/application ID new|contacted|booked")
		}
		return protectedReply(bot.changeApplicationStatus(ctx, chatID, fields[0], fields[1]))
	default:
		if bot.learning != nil {
			return bot.portalMenu(ctx, chatID)
		}
		return protectedReply(bot.tutorCommandHelp())
	}
}

func (bot *Bot) tutorCommandHelp() string {
	help := "Команды преподавателя\n\n" +
		"/students — ученики с активным доступом и карточки плана\n" +
		"/cards — карточки рабочего плана\n" +
		"/addstudent Имя — добавить карточку в рабочий план\n" +
		"/invite Почта | Имя — создать ссылку для аккаунта ученика\n"
	if bot.applicationAccess.AllowsDetails() {
		help += "/applications — последние заявки и их статусы\n"
	}
	if bot.applicationAccess.AllowsChanges() {
		help += "/application ID new|contacted|booked — изменить статус\n"
	}
	return help + "/apply — подать заявку на занятие\n\n" + bot.publicURL + "/dashboard"
}

func (bot *Bot) updateKey(kind string, chatID, updateID int64) string {
	botID, _, _ := strings.Cut(bot.token, ":")
	sum := sha256.Sum256(fmt.Appendf(nil, "repet-telegram/%s/%s/%d/%d", kind, botID, chatID, updateID))
	sum[6] = (sum[6] & 0x0f) | 0x80
	sum[8] = (sum[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", sum[:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}

func botOffset(input string) (int, bool) {
	if input == "" {
		return 0, true
	}
	n, err := strconv.Atoi(input)
	return n, err == nil && n >= 0 && n <= 100000
}

func (bot *Bot) students(ctx context.Context, chatID int64, input string) string {
	offset, ok := botOffset(input)
	if !ok {
		return "Формат команды\n/students [смещение]"
	}
	var page struct {
		Students []struct {
			Name string `json:"name"`
		} `json:"students"`
		NextOffset *int `json:"next_offset"`
	}
	err := bot.site.request(ctx, chatID, http.MethodGet, "/students?offset="+strconv.Itoa(offset), nil, &page, "")
	if err != nil {
		return botSiteError(err)
	}
	lines := []string{"Ученики с активным доступом"}
	for _, student := range page.Students {
		lines = append(lines, "• "+student.Name)
	}
	if len(page.Students) == 0 {
		lines = append(lines, "На этой странице пока никого нет.")
	}
	if page.NextOffset != nil {
		lines = append(lines, fmt.Sprintf("Следующая страница /students %d", *page.NextOffset))
	}
	if offset == 0 {
		lines = append(lines, "", bot.cards(ctx, chatID, ""))
	}
	return strings.Join(lines, "\n")
}

func (bot *Bot) cards(ctx context.Context, chatID int64, input string) string {
	offset, ok := botOffset(input)
	if !ok {
		return "Формат команды\n/cards [смещение]"
	}
	var plan domain.TutorPlan
	if err := bot.site.request(ctx, chatID, http.MethodGet, "/planner", nil, &plan, ""); err != nil {
		return "Карточки рабочего плана\n" + botSiteError(err)
	}
	lines := []string{"Карточки рабочего плана"}
	if offset >= len(plan.Students) {
		return lines[0] + "\nНа этой странице пока нет карточек."
	}
	end := min(offset+botPageSize, len(plan.Students))
	for _, card := range plan.Students[offset:end] {
		lines = append(lines, "• "+card.Name)
	}
	if end < len(plan.Students) {
		lines = append(lines, fmt.Sprintf("Следующая страница /cards %d", end))
	}
	return strings.Join(lines, "\n")
}

func (bot *Bot) addStudent(ctx context.Context, chatID, updateID int64, name string) string {
	if name == "" {
		return "Формат команды\n/addstudent Имя ученика"
	}
	requestID := bot.updateKey("student-card", chatID, updateID)
	body := map[string]string{"name": name, "request_id": requestID}
	var card domain.PlanStudent
	if err := bot.site.post(ctx, chatID, "/planner/students", body, &card, ""); err != nil {
		return botSiteError(err)
	}
	if card.ID != requestID {
		return "Сайт не подтвердил сохранение. Проверьте /students."
	}
	return "Карточка сохранена в рабочем плане на сайте и доступна в /students.\n" + bot.publicURL + "/calendar/planner"
}

func (bot *Bot) inviteStudent(ctx context.Context, chatID, updateID int64, input string) botReply {
	email, name, _ := strings.Cut(input, "|")
	email, name = strings.TrimSpace(email), strings.TrimSpace(name)
	if email == "" {
		return protectedReply("Формат команды\n/invite Почта | Имя ученика")
	}
	body := map[string]string{"student_email": email, "student_name": name}
	var invite struct {
		AcceptURL string `json:"accept_url"`
	}
	if err := bot.site.post(ctx, chatID, "/invitations", body, &invite, bot.updateKey("invitation", chatID, updateID)); err != nil {
		return protectedReply(botSiteError(err))
	}
	if !botInvitationPath.MatchString(invite.AcceptURL) {
		return protectedReply("Сайт не вернул ссылку. Откройте кабинет, чтобы проверить приглашение.")
	}
	return botReply{
		text:      "Передайте эту ссылку ученику. После подтверждения почты и принятия приглашения ученик появится у вас на сайте и в /students.\n" + bot.publicURL + invite.AcceptURL,
		shareable: true,
	}
}

func (bot *Bot) applicationCabinet() string {
	return "Откройте заявки в кабинете преподавателя.\n" + bot.publicURL + "/dashboard#tutor-applications"
}

func (bot *Bot) applications(ctx context.Context, chatID int64, input string) string {
	if !bot.applicationAccess.AllowsDetails() {
		return bot.applicationCabinet()
	}
	offset, ok := botOffset(input)
	if !ok {
		return "Формат команды\n/applications [смещение]"
	}
	var page struct {
		Applications []domain.TutorApplication `json:"applications"`
		NewCount     int                       `json:"new_count"`
		NextOffset   *int                      `json:"next_offset"`
	}
	err := bot.site.request(ctx, chatID, http.MethodGet, "/applications?offset="+strconv.Itoa(offset), nil, &page, "")
	if err != nil {
		return botSiteError(err)
	}
	lines := []string{fmt.Sprintf("Заявки · новых %d", page.NewCount)}
	for _, a := range page.Applications {
		lines = append(lines, "", a.Name+" · "+applicationStatusLabel(a.Status), a.Contact+" · "+domain.TutorApplicationGoalLabel(a.Goal), a.ID)
	}
	if len(page.Applications) == 0 {
		lines = append(lines, "На этой странице пока нет заявок.")
	} else if bot.applicationAccess.AllowsChanges() {
		lines = append(lines, "", "Изменить статус /application ID new|contacted|booked")
	}
	if page.NextOffset != nil {
		lines = append(lines, fmt.Sprintf("Следующая страница /applications %d", *page.NextOffset))
	}
	return strings.Join(lines, "\n")
}

func applicationStatusLabel(status string) string {
	switch status {
	case "new":
		return "Новая"
	case "contacted":
		return "Связались"
	case "booked":
		return "Записан"
	default:
		return ""
	}
}

func (bot *Bot) changeApplicationStatus(ctx context.Context, chatID int64, id, status string) string {
	if !bot.applicationAccess.AllowsChanges() {
		return "Измените статус заявки в кабинете преподавателя."
	}
	label := applicationStatusLabel(status)
	if !platform.ValidUUID(id) || label == "" {
		return "Проверьте ID и статус заявки."
	}
	var application domain.TutorApplication
	err := bot.site.request(ctx, chatID, http.MethodPatch, "/applications/"+id, map[string]string{"status": status}, &application, "")
	if err != nil {
		return botSiteError(err)
	}
	if !strings.EqualFold(application.ID, id) || application.Status != status {
		return "Сайт не подтвердил изменение. Проверьте /applications."
	}
	return "Статус заявки обновлён на сайте и в Telegram."
}

func (bot *Bot) applicationHelp() string {
	return "Заявка на занятие в Репете\n\n" +
		"/apply Имя | Контакт | Цель | Класс | Комментарий | согласен " + domain.TutorApplicationNoticeVersion + "\n\n" +
		"Укажите телефон, почту или @username. Цель — школа, ОГЭ, ЕГЭ или другое. Вместо класса и комментария можно поставить дефис.\n\n" +
		"Анкета передаётся через Telegram и сохраняется в кабинете преподавателя для ответа. Ознакомьтесь с условиями и укажите слово «согласен» или «согласна» и редакцию из примера.\n" + bot.publicURL + domain.TutorApplicationNoticePath
}

func (bot *Bot) submitApplication(ctx context.Context, chatID, updateID int64, input string) string {
	fields := strings.Split(input, "|")
	if len(fields) != 6 {
		return bot.applicationHelp()
	}
	for i := range fields {
		fields[i] = strings.TrimSpace(fields[i])
	}
	consent := strings.Fields(strings.ToLower(fields[5]))
	goal := applicationGoal(fields[2])
	if len(consent) != 2 || (consent[0] != "согласен" && consent[0] != "согласна") || goal == "" || fields[0] == "" || fields[1] == "" {
		return bot.applicationHelp()
	}
	body := struct {
		domain.TutorApplicationFields
		Consent        bool   `json:"consent"`
		ConsentVersion string `json:"consent_version"`
	}{
		TutorApplicationFields: domain.TutorApplicationFields{
			Name: fields[0], Contact: fields[1], Goal: goal, Grade: optionalApplicationField(fields[3]), Note: optionalApplicationField(fields[4]),
		},
		Consent: true, ConsentVersion: consent[1],
	}
	var result struct {
		Status string `json:"status"`
	}
	if err := bot.site.post(ctx, chatID, "/applications", body, &result, bot.updateKey("application", chatID, updateID)); err != nil {
		var statusErr botStatusError
		if errors.As(err, &statusErr) && int(statusErr) == http.StatusConflict {
			return bot.applicationHelp()
		}
		return botSiteError(err)
	}
	if result.Status != "sent" {
		return "Сайт не подтвердил приём заявки. Попробуйте позже."
	}
	return "Заявка сохранена. Преподаватель сможет ответить по указанному контакту."
}

func optionalApplicationField(value string) string {
	if value == "-" {
		return ""
	}
	return value
}

func applicationGoal(value string) string {
	switch strings.ToLower(value) {
	case "школа", "school":
		return "school"
	case "огэ", "oge":
		return "oge"
	case "егэ", "ege":
		return "ege"
	case "другое", "other":
		return "other"
	default:
		return ""
	}
}
