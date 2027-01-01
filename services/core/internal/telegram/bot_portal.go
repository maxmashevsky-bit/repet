package telegram

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

type botButton struct {
	Text string `json:"text"`
	URL  string `json:"url,omitempty"`
	Data string `json:"callback_data,omitempty"`
}

func portalReply(text string, rows ...[]botButton) botReply {
	return botReply{text: text, buttons: rows}
}

func menuButton() []botButton {
	return []botButton{{Text: "Открыть меню", Data: "menu:open"}}
}

func (bot *Bot) roleSelection() botReply {
	return portalReply("Репет\n\nКто вы? Выберите роль, чтобы подключить свой кабинет.",
		[]botButton{{Text: "Ученик", Data: "menu:student"}},
		[]botButton{{Text: "Родитель", Data: "menu:guardian"}},
		[]botButton{{Text: "Преподаватель", Data: "menu:tutor"}},
		[]botButton{{Text: "Записаться на занятия", URL: bot.publicURL + "/#pricing"}})
}

func (bot *Bot) setupRole(role, text string) botReply {
	return portalReply(text, []botButton{{Text: "Продолжить в Репете", URL: bot.publicURL + "/settings?channel=telegram&intent=" + role + "#telegram"}}, menuButton())
}

func (bot *Bot) portalMenu(ctx context.Context, chatID int64) botReply {
	var menu domain.TelegramMenu
	err := bot.site.request(ctx, chatID, http.MethodGet, "/portal/menu", nil, &menu, "")
	if errors.Is(err, botStatusError(http.StatusNotFound)) {
		return bot.roleSelection()
	}
	if err != nil {
		return portalReply(botSiteError(err), menuButton())
	}
	if !menu.Student && !menu.Guardian && !menu.Tutor {
		return bot.roleSelection()
	}
	var rows [][]botButton
	if menu.Student || menu.TutorReady {
		rows = append(rows, []botButton{recordsButton("Расписание", "calendar", "", 0), recordsButton("Домашние задания", "homework", "", 0)})
	}
	if menu.Guardian {
		rows = append(rows, []botButton{recordsButton("Расписание и ДЗ ребёнка", "children", "", 0)},
			[]botButton{{Text: "Отправить чек", Data: "r:list:0"}, {Text: "Семейный кабинет", URL: bot.publicURL + "/family"}})
	}
	if menu.TutorReady {
		rows = append(rows, []botButton{recordsButton("Мои ученики", "students", "", 0), recordsButton("Карточки плана", "cards", "", 0)},
			[]botButton{{Text: "Чеки на проверку", URL: bot.publicURL + "/family?view=payments#payment-queue"}},
			[]botButton{{Text: "Команды преподавателя", Data: "menu:commands"}})
	} else if menu.Tutor {
		rows = append(rows, []botButton{{Text: "Подтвердить доступ преподавателя", Data: "menu:tutor"}})
	}
	rows = append(rows, []botButton{{Text: "Настройки уведомлений", URL: bot.learning.settingsURL}},
		[]botButton{{Text: "Подключить другую роль", Data: "menu:roles"}})
	return portalReply("Репет · меню кабинета", rows...)
}

func (bot *Bot) portalCallback(ctx context.Context, chatID int64, data string) botReply {
	if data, ok := strings.CutPrefix(data, "menu:data:"); ok && len(data) <= 64-len("menu:data:") {
		return bot.recordsCallback(ctx, chatID, data)
	}
	switch data {
	case "menu:open":
		return bot.portalMenu(ctx, chatID)
	case "menu:roles":
		return bot.roleSelection()
	case "menu:student":
		return bot.setupRole("student", "Войдите в «Репет» и подтвердите почту. Для меню ученика понадобится приглашение на занятия и подтверждение привязки Telegram.")
	case "menu:guardian":
		return bot.setupRole("guardian", "Войдите в «Репет», подтвердите почту, примите приглашение в семейный кабинет и привяжите Telegram.")
	case "menu:tutor":
		return bot.setupRole("tutor", "Для доступа нужны личное приглашение преподавателю, подтверждённая почта и двухфакторный вход в «Репет». Завершите привязку в кабинете.")
	case "menu:commands":
		var menu domain.TelegramMenu
		if err := bot.site.request(ctx, chatID, http.MethodGet, "/portal/menu", nil, &menu, ""); err == nil && menu.TutorReady {
			return portalReply(bot.tutorCommandHelp(), menuButton())
		}
		return portalReply("Подтвердите привязку аккаунта преподавателя в «Репете».", menuButton())
	}
	if len(data) <= 64 && strings.HasPrefix(data, "r:") {
		return bot.receiptCallback(ctx, chatID, strings.Split(data, ":"))
	}
	return portalReply("Эта кнопка больше не действует.", menuButton())
}

func (bot *Bot) receiptTargets(ctx context.Context, chatID int64, offset int) botReply {
	if offset == 0 {
		draft, err := bot.receiptAction(ctx, chatID, domain.TelegramReceiptAction{Action: "status"})
		if err == nil && draft.PaymentID == "" {
			return receiptStep(draft)
		}
		if err != nil && !errors.Is(err, botStatusError(http.StatusNotFound)) {
			return receiptFailure(err)
		}
	}
	var targets domain.TelegramReceiptTargets
	path := "/portal/receipt-targets?offset=" + strconv.Itoa(offset)
	if err := bot.site.request(ctx, chatID, http.MethodGet, path, nil, &targets, ""); err != nil {
		return portalReply(botSiteError(err), menuButton())
	}
	if len(targets.Items) == 0 {
		return bot.setupRole("guardian", "Чтобы отправить чек, нужен подтверждённый семейный доступ и тариф занятия в «Репете».")
	}
	rows := make([][]botButton, 0, len(targets.Items)+2)
	for _, target := range targets.Items {
		label := []rune(target.StudentName + " · " + target.TutorName)
		if len(label) > 48 {
			label = append(label[:47], '…')
		}
		rows = append(rows, []botButton{{Text: string(label), Data: "r:select:" + target.RelationID}})
	}
	if targets.NextOffset != nil {
		rows = append(rows, []botButton{{Text: "Следующие", Data: "r:list:" + strconv.Itoa(*targets.NextOffset)}})
	}
	return portalReply("Выберите ребёнка и преподавателя, которому отправляете чек.", append(rows, menuButton())...)
}

func (bot *Bot) receiptAction(ctx context.Context, chatID int64, input domain.TelegramReceiptAction) (domain.TelegramReceiptDraft, error) {
	var draft domain.TelegramReceiptDraft
	err := bot.site.post(ctx, chatID, "/portal/receipt", input, &draft, "")
	return draft, err
}

func receiptCancel(id string) []botButton {
	return []botButton{{Text: "Отменить", Data: "r:cancel:" + id}}
}

func receiptRestart() []botButton {
	return []botButton{{Text: "Отправить чек", Data: "r:list:0"}}
}

func (bot *Bot) receiptCallback(ctx context.Context, chatID int64, parts []string) botReply {
	if len(parts) != 3 {
		return portalReply("Откройте новую форму отправки чека.", receiptRestart())
	}
	id := parts[2]
	if parts[1] == "list" {
		offset, err := strconv.Atoi(id)
		if err == nil && offset >= 0 && offset <= 4096 {
			return bot.receiptTargets(ctx, chatID, offset)
		}
	}
	if !platform.ValidUUID(id) {
		return portalReply("Откройте новую форму отправки чека.", receiptRestart())
	}
	switch parts[1] {
	case "select":
		draft, err := bot.receiptAction(ctx, chatID, domain.TelegramReceiptAction{Action: "select", RelationID: id})
		if errors.Is(err, botStatusError(http.StatusConflict)) {
			return portalReply("Чтобы выбрать другого получателя, сначала откройте текущий чек и нажмите «Отменить».",
				[]botButton{{Text: "Открыть текущий чек", Data: "r:list:0"}})
		}
		if err != nil {
			return receiptFailure(err)
		}
		return receiptStep(draft)
	case "cancel":
		if _, err := bot.receiptAction(ctx, chatID, domain.TelegramReceiptAction{Action: "cancel", DraftID: id}); err != nil {
			return receiptFailure(err)
		}
		return portalReply("Форма отправки закрыта.", menuButton())
	case "send":
		return bot.submitReceipt(ctx, chatID, id)
	default:
		return portalReply("Откройте новую форму отправки чека.", receiptRestart())
	}
}

const botReceiptLimit = 512 << 10

type botReceiptFile struct {
	ID       string `json:"file_id"`
	Size     int64  `json:"file_size"`
	MIMEType string `json:"mime_type"`
	Name     string `json:"file_name"`
}

func receiptMoney(kopecks int64) string {
	return fmt.Sprintf("%d,%02d ₽", kopecks/100, kopecks%100)
}

func receiptFailure(err error) botReply {
	if errors.Is(err, botStatusError(http.StatusNotFound)) {
		return portalReply("Форма отправки истекла или оплата недоступна.", receiptRestart())
	}
	return portalReply(botSiteError(err), receiptRestart())
}

func receiptParties(draft domain.TelegramReceiptDraft) string {
	return "Ученик: " + strings.Join(strings.Fields(draft.StudentName), " ") +
		"\nПреподаватель: " + strings.Join(strings.Fields(draft.TutorName), " ")
}

func receiptStep(draft domain.TelegramReceiptDraft) botReply {
	if draft.FileID != "" {
		return receiptConfirmation(draft)
	}
	if draft.Lessons > 0 {
		return portalReply(receiptParties(draft)+"\nК оплате "+receiptMoney(draft.Price*int64(draft.Lessons))+
			". Пришлите скриншот чека в PNG или JPEG до 512 КБ.", receiptCancel(draft.ID))
	}
	return portalReply(receiptParties(draft)+"\nСколько занятий оплачено? Пришлите число от 1 до 1000.\nЦена за занятие: "+
		receiptMoney(draft.Price)+".", receiptCancel(draft.ID))
}

func (bot *Bot) receiptMessage(ctx context.Context, m *botMessage) botReply {
	count, numberErr := strconv.Atoi(strings.TrimSpace(m.Text))
	if len(m.Photo) == 0 && m.Document == nil && numberErr != nil {
		return botReply{}
	}
	chatID := m.Chat.ID
	draft, err := bot.receiptAction(ctx, chatID, domain.TelegramReceiptAction{Action: "status"})
	if errors.Is(err, botStatusError(http.StatusNotFound)) {
		return botReply{}
	}
	if err != nil {
		return receiptFailure(err)
	}
	if draft.PaymentID != "" {
		return botReply{}
	}
	if draft.FileID != "" {
		return receiptConfirmation(draft)
	}
	if numberErr == nil {
		if count < 1 || count > 1000 {
			return portalReply("Пришлите число от 1 до 1000.", receiptCancel(draft.ID))
		}
		draft, err = bot.receiptAction(ctx, chatID, domain.TelegramReceiptAction{Action: "quantity", DraftID: draft.ID, Lessons: count})
		if err != nil {
			return receiptFailure(err)
		}
		return receiptStep(draft)
	}
	if draft.Lessons == 0 {
		return portalReply("Сначала пришлите количество оплаченных занятий от 1 до 1000.", receiptCancel(draft.ID))
	}
	fileID, filename := receiptAttachment(m)
	if fileID == "" {
		return portalReply("Пришлите изображение в PNG или JPEG до 512 КБ.", receiptCancel(draft.ID))
	}
	draft, err = bot.receiptAction(ctx, chatID, domain.TelegramReceiptAction{Action: "attach", DraftID: draft.ID, FileID: fileID, Filename: filename})
	if err != nil {
		return receiptFailure(err)
	}
	return receiptConfirmation(draft)
}

func receiptAttachment(m *botMessage) (string, string) {
	if doc := m.Document; doc != nil {
		if doc.Size <= botReceiptLimit && doc.ID != "" {
			name := strings.ToLower(doc.Name)
			switch {
			case doc.MIMEType == "image/png" || doc.MIMEType == "" && strings.HasSuffix(name, ".png"):
				return doc.ID, "receipt.png"
			case doc.MIMEType == "image/jpeg" || doc.MIMEType == "" && (strings.HasSuffix(name, ".jpg") || strings.HasSuffix(name, ".jpeg")):
				return doc.ID, "receipt.jpg"
			}
		}
		return "", ""
	}
	for i := len(m.Photo) - 1; i >= 0; i-- {
		if m.Photo[i].ID != "" && m.Photo[i].Size <= botReceiptLimit {
			return m.Photo[i].ID, "receipt.jpg"
		}
	}
	return "", ""
}

func receiptConfirmation(draft domain.TelegramReceiptDraft) botReply {
	return portalReply(receiptParties(draft)+fmt.Sprintf("\nЗанятий: %d. Сумма: %s. Отправить чек преподавателю?", draft.Lessons, receiptMoney(draft.Price*int64(draft.Lessons))),
		[]botButton{{Text: "Подтвердить отправку", Data: "r:send:" + draft.ID}}, receiptCancel(draft.ID))
}

func (bot *Bot) submitReceipt(ctx context.Context, chatID int64, id string) botReply {
	draft, err := bot.receiptAction(ctx, chatID, domain.TelegramReceiptAction{Action: "review", DraftID: id})
	if err != nil {
		return receiptFailure(err)
	}
	if draft.PaymentID == "" {
		data, err := bot.downloadReceipt(ctx, draft.FileID)
		if err != nil {
			return portalReply("Не удалось загрузить изображение чека. Повторите подтверждение или выберите файл заново.",
				[]botButton{{Text: "Повторить отправку", Data: "r:send:" + id}}, receiptCancel(id))
		}
		_, err = bot.receiptAction(ctx, chatID, domain.TelegramReceiptAction{Action: "submit", DraftID: id, FileID: draft.FileID, Receipt: data})
		if err != nil {
			switch {
			case errors.Is(err, botStatusError(http.StatusBadRequest)):
				return portalReply("Файл не удалось принять как PNG или JPEG. Отмените отправку и выберите другое изображение.", receiptCancel(id))
			case errors.Is(err, botStatusError(http.StatusConflict)):
				return portalReply("Тариф изменился или по этим занятиям уже есть чек. Проверьте оплату в семейном кабинете.",
					[]botButton{{Text: "Открыть семейный кабинет", URL: bot.publicURL + "/family"}}, receiptCancel(id))
			}
			return receiptFailure(err)
		}
	}
	return portalReply("Чек отправлен преподавателю на проверку.",
		[]botButton{{Text: "Открыть семейный кабинет", URL: bot.publicURL + "/family"}}, menuButton())
}

var receiptFilePath = regexp.MustCompile(`^(?:[A-Za-z0-9_-]+/)*[A-Za-z0-9_-]+\.[A-Za-z0-9]+$`)

func (bot *Bot) downloadReceipt(ctx context.Context, fileID string) ([]byte, error) {
	var file struct {
		Path string `json:"file_path"`
		Size int64  `json:"file_size"`
	}
	if err := bot.telegramRequest(ctx, bot.client, "getFile", map[string]string{"file_id": fileID}, &file); err != nil {
		return nil, err
	}
	if !receiptFilePath.MatchString(file.Path) || file.Size > botReceiptLimit {
		return nil, errors.New("invalid Telegram receipt metadata")
	}
	origin := bot.learning.client.origin
	if origin == "" {
		origin = "https://api.telegram.org"
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/file/bot"+url.PathEscape(bot.token)+"/"+file.Path, nil)
	if err != nil {
		return nil, errors.New("could not create Telegram file request")
	}
	response, err := bot.client.Do(request) // #nosec G704 -- Telegram or the configured emulator, fixed path segments and redirects disabled.
	if err != nil {
		return nil, errors.New("could not download Telegram file")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.ContentLength > botReceiptLimit {
		return nil, errors.New("file is unavailable from Telegram or too large")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, botReceiptLimit+1))
	if err != nil || len(data) == 0 || len(data) > botReceiptLimit {
		return nil, errors.New("could not read Telegram file")
	}
	return data, nil
}
