package bot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"tg-bot-delivery/internal/codes"
	"tg-bot-delivery/internal/orders"
	"tg-bot-delivery/internal/pricing"
	"tg-bot-delivery/internal/storage"
)

// Кнопки главного меню и мастеров.
const (
	btnOrder      = "🚚 Отправить посылку"
	btnPrice      = "💰 Стоимость"
	btnProhibited = "🚫 Что не возим"
	btnMyOrders   = "📦 Мои заказы"
	btnPVZ        = "📍 Наш ПВЗ"
	btnHow        = "❓ Как это работает"
	btnAdmin      = "📋 Очередь заявок"
	btnYes        = "Да, всё верно"
	btnCancel     = "Отмена"

	adminListLimit = 20
)

// Button — кнопка клавиатуры. Contact запрашивает телефон.
type Button struct {
	Text    string
	Contact bool
}

// Keyboard — ряды кнопок.
type Keyboard [][]Button

// Messenger отправляет сообщения в Telegram.
type Messenger interface {
	Send(chatID int64, text string, keyboard Keyboard) error
}

// Update — входящее событие от Telegram.
type Update struct {
	ChatID   int64
	UserID   int64
	UserName string
	Text     string
	Phone    string
}

// Options — настройки бота.
type Options struct {
	SecretKey []byte
	AdminIDs  map[int64]bool
	Location  *time.Location
}

type step int

const (
	stepNone step = iota
	stepName
	stepPhone
	stepMarketplace
	stepHub
	stepCode
	stepConfirm
)

type session struct {
	Step        step
	Name        string
	Marketplace string
	HubID       int64
	PickupCode  string
}

// Bot обрабатывает сообщения и хранит состояние диалогов.
type Bot struct {
	repo          *storage.Repo
	msg           Messenger
	key           []byte
	admins        map[int64]bool
	loc           *time.Location
	now           func() time.Time
	newPublicCode func() (string, error)

	mu       sync.Mutex
	sessions map[int64]*session
}

// New создаёт бота.
func New(repo *storage.Repo, msg Messenger, opts Options) *Bot {
	loc := opts.Location
	if loc == nil {
		loc = time.UTC
	}
	return &Bot{
		repo:          repo,
		msg:           msg,
		key:           opts.SecretKey,
		admins:        opts.AdminIDs,
		loc:           loc,
		now:           time.Now,
		newPublicCode: codes.NewPublicCode,
		sessions:      make(map[int64]*session),
	}
}

func (b *Bot) isAdmin(telegramID int64) bool {
	return b.admins[telegramID]
}

func (b *Bot) send(chatID int64, text string, kb Keyboard) error {
	return b.msg.Send(chatID, text, kb)
}

func (b *Bot) session(chatID int64) session {
	b.mu.Lock()
	defer b.mu.Unlock()
	s, ok := b.sessions[chatID]
	if !ok {
		return session{}
	}
	return *s
}

func (b *Bot) setSession(chatID int64, s session) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sessions[chatID] = &s
}

func (b *Bot) resetSession(chatID int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.sessions, chatID)
}

// Handle обрабатывает одно входящее сообщение.
func (b *Bot) Handle(ctx context.Context, u Update) error {
	if u.ChatID != u.UserID {
		return b.send(u.ChatID, "Бот работает только в личном чате. Напишите мне в личные сообщения.", nil)
	}

	text := strings.TrimSpace(u.Text)

	if strings.HasPrefix(text, "/") {
		return b.handleCommand(ctx, u, text)
	}

	sess := b.session(u.ChatID)
	if sess.Step == stepName || sess.Step == stepPhone {
		return b.handleRegistration(ctx, u, text, sess)
	}

	usr, err := b.repo.UserByTelegramID(ctx, u.UserID)
	if errors.Is(err, storage.ErrNotFound) {
		return b.startRegistration(u.ChatID)
	}
	if err != nil {
		return err
	}

	if sess.Step != stepNone {
		return b.handleWizard(ctx, u, text, sess, usr)
	}
	return b.handleMenu(ctx, u, text, usr)
}

func (b *Bot) handleCommand(ctx context.Context, u Update, text string) error {
	fields := strings.Fields(text)
	cmd := strings.ToLower(fields[0])
	if i := strings.Index(cmd, "@"); i > 0 {
		cmd = cmd[:i]
	}

	switch cmd {
	case "/start", "/help":
		b.resetSession(u.ChatID)
		usr, err := b.repo.UserByTelegramID(ctx, u.UserID)
		if errors.Is(err, storage.ErrNotFound) {
			return b.startRegistration(u.ChatID)
		}
		if err != nil {
			return err
		}
		return b.sendMainMenu(u.ChatID, usr)

	case "/admin":
		b.resetSession(u.ChatID)
		return b.adminQueue(ctx, u)

	case "/cancel":
		if len(fields) < 2 {
			return b.send(u.ChatID, "Укажите код заявки: /cancel КОД", nil)
		}
		return b.cancelOrder(ctx, u, fields[1])

	case "/order":
		if len(fields) < 2 {
			return b.send(u.ChatID, "Укажите код заявки: /order КОД", nil)
		}
		return b.adminCard(ctx, u, fields[1])

	case "/problems":
		return b.adminProblems(ctx, u)

	case "/myorder":
		if len(fields) < 2 {
			return b.send(u.ChatID, "Укажите код заявки: /myorder КОД", nil)
		}
		return b.myOrderCard(ctx, u, fields[1])

	case "/problem":
		if len(fields) < 3 {
			return b.send(u.ChatID, "Формат: /problem КОД причина", nil)
		}
		return b.adminProblem(ctx, u, fields[1], strings.Join(fields[2:], " "))
	}

	usr, err := b.repo.UserByTelegramID(ctx, u.UserID)
	if errors.Is(err, storage.ErrNotFound) {
		return b.startRegistration(u.ChatID)
	}
	if err != nil {
		return err
	}
	return b.handleMenu(ctx, u, text, usr)
}

func (b *Bot) startRegistration(chatID int64) error {
	b.setSession(chatID, session{Step: stepName})
	return b.send(chatID, "Здравствуйте! Я бот доставки из ПВЗ Ozon и Wildberries.\n\nКак вас зовут? Напишите имя и фамилию.", nil)
}

func (b *Bot) handleRegistration(ctx context.Context, u Update, text string, sess session) error {
	switch sess.Step {
	case stepName:
		if len([]rune(text)) < 2 {
			return b.send(u.ChatID, "Напишите имя и фамилию — хотя бы два символа.", nil)
		}
		sess.Step = stepPhone
		sess.Name = text
		b.setSession(u.ChatID, sess)
		return b.send(u.ChatID,
			fmt.Sprintf("Спасибо, %s! Теперь пришлите телефон — кнопкой ниже или текстом.", text),
			Keyboard{{{Text: "Отправить контакт", Contact: true}}})

	case stepPhone:
		phone := strings.TrimSpace(u.Phone)
		if phone == "" {
			phone = text
		}
		if !validPhone(phone) {
			return b.send(u.ChatID,
				"Не похоже на телефон. Пришлите номер кнопкой ниже или текстом, например +7 999 000-00-00.",
				Keyboard{{{Text: "Отправить контакт", Contact: true}}})
		}

		usr, err := b.repo.CreateUser(ctx, u.UserID, sess.Name, phone)
		if errors.Is(err, storage.ErrConflict) {
			usr, err = b.repo.UserByTelegramID(ctx, u.UserID)
		}
		if err != nil {
			return err
		}

		b.resetSession(u.ChatID)
		return b.sendMainMenu(u.ChatID, usr)
	}

	return b.send(u.ChatID, "Начните заново: /start", nil)
}

func validPhone(s string) bool {
	digits := 0
	for _, r := range s {
		switch {
		case unicode.IsDigit(r):
			digits++
		case r == '+', r == ' ', r == '-', r == '(', r == ')':
		default:
			return false
		}
	}
	return digits >= 10
}

func (b *Bot) sendMainMenu(chatID int64, usr *storage.User) error {
	return b.send(chatID, fmt.Sprintf("Главное меню:\n\nВыберите раздел. %s", usr.Name), b.mainMenu(chatID))
}

func (b *Bot) mainMenu(chatID int64) Keyboard {
	kb := Keyboard{
		{{Text: btnOrder}},
		{{Text: btnPrice}, {Text: btnProhibited}},
		{{Text: btnMyOrders}, {Text: btnPVZ}},
		{{Text: btnHow}},
	}
	if b.isAdmin(chatID) {
		kb = append(kb, []Button{{Text: btnAdmin}})
	}
	return kb
}

func (b *Bot) handleMenu(ctx context.Context, u Update, text string, usr *storage.User) error {
	switch text {
	case btnOrder:
		return b.startOrder(u.ChatID)
	case btnPrice:
		return b.send(u.ChatID, pricingText(), b.mainMenu(u.ChatID))
	case btnProhibited:
		return b.send(u.ChatID, prohibitedText, b.mainMenu(u.ChatID))
	case btnMyOrders:
		return b.myOrders(ctx, u.ChatID, usr)
	case btnPVZ:
		return b.localPVZ(ctx, u.ChatID)
	case btnHow:
		return b.howItWorks(ctx, u.ChatID)
	case btnAdmin:
		return b.adminQueue(ctx, u)
	}
	return b.send(u.ChatID, "Не понял. Выберите пункт меню.", b.mainMenu(u.ChatID))
}

func (b *Bot) startOrder(chatID int64) error {
	b.setSession(chatID, session{Step: stepMarketplace})
	return b.send(chatID,
		"Шаг 1 из 3. Выберите маркетплейс, где оформлен заказ.",
		Keyboard{
			{{Text: "Ozon"}, {Text: "Wildberries"}},
			{{Text: btnCancel}},
		})
}

func (b *Bot) handleWizard(ctx context.Context, u Update, text string, sess session, usr *storage.User) error {
	if text == btnCancel {
		b.resetSession(u.ChatID)
		return b.sendMainMenu(u.ChatID, usr)
	}

	switch sess.Step {
	case stepMarketplace:
		var marketplace string
		switch strings.ToLower(text) {
		case "ozon":
			marketplace = "ozon"
		case "wildberries", "wb":
			marketplace = "wb"
		default:
			return b.send(u.ChatID, "Выберите Ozon или Wildberries.", Keyboard{
				{{Text: "Ozon"}, {Text: "Wildberries"}},
				{{Text: btnCancel}},
			})
		}
		sess.Marketplace = marketplace
		sess.Step = stepHub
		b.setSession(u.ChatID, sess)
		return b.askHub(ctx, u.ChatID)

	case stepHub:
		hubs, err := b.repo.Hubs(ctx)
		if err != nil {
			return err
		}
		for _, hub := range hubs {
			if strings.EqualFold(text, hub.Address) {
				sess.HubID = hub.ID
				sess.Step = stepCode
				b.setSession(u.ChatID, sess)
				return b.send(u.ChatID,
					"Шаг 3 из 3. Пришлите код выдачи из приложения Ozon или Wildberries.\n\nНомер заказа указывать не обязательно.",
					Keyboard{{{Text: btnCancel}}})
			}
		}
		return b.askHub(ctx, u.ChatID)

	case stepCode:
		code := strings.TrimSpace(text)
		if !validPickupCode(code) {
			return b.send(u.ChatID,
				"Не получилось: код выдачи должен быть от 3 до 32 символов — буквы, цифры и дефис. Пришлите ещё раз.",
				Keyboard{{{Text: btnCancel}}})
		}
		sess.PickupCode = code
		sess.Step = stepConfirm
		b.setSession(u.ChatID, sess)
		return b.confirmOrder(ctx, u.ChatID, sess)

	case stepConfirm:
		switch text {
		case btnYes:
			return b.createOrder(ctx, u.ChatID, sess, usr)
		default:
			return b.send(u.ChatID, "Подтвердите заявку или отмените её.", Keyboard{
				{{Text: btnYes}},
				{{Text: btnCancel}},
			})
		}
	}

	b.resetSession(u.ChatID)
	return b.sendMainMenu(u.ChatID, usr)
}

func validPickupCode(code string) bool {
	n := len([]rune(code))
	if n < 3 || n > 32 {
		return false
	}
	for _, r := range code {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' {
			return false
		}
	}
	return true
}

func (b *Bot) askHub(ctx context.Context, chatID int64) error {
	hubs, err := b.repo.Hubs(ctx)
	if err != nil {
		return err
	}
	rows := make(Keyboard, 0, len(hubs)+1)
	for _, hub := range hubs {
		rows = append(rows, []Button{{Text: hub.Address}})
	}
	rows = append(rows, []Button{{Text: btnCancel}})
	return b.send(chatID, "Шаг 2 из 3. Выберите хаб, куда приехала посылка.", rows)
}

func (b *Bot) confirmOrder(ctx context.Context, chatID int64, sess session) error {
	hub, err := b.repo.PVZByID(ctx, sess.HubID)
	if err != nil {
		return err
	}
	text := fmt.Sprintf(
		"Проверьте заявку:\n\nМаркетплейс: %s\nХаб: %s\nКод выдачи: %s\n\nОтправляя заявку, вы подтверждаете, что ознакомились с тарифами и списком «Что не возим».\n\nВсё верно?",
		marketplaceTitle(sess.Marketplace), hub.Address, sess.PickupCode)
	return b.send(chatID, text, Keyboard{
		{{Text: btnYes}},
		{{Text: btnCancel}},
	})
}

func (b *Bot) createOrder(ctx context.Context, chatID int64, sess session, usr *storage.User) error {
	enc, err := codes.Encrypt(b.key, []byte(sess.PickupCode))
	if err != nil {
		return err
	}
	hash := codes.HashCode(b.key, sess.PickupCode)

	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		public, err := b.newPublicCode()
		if err != nil {
			return err
		}

		o, err := b.repo.CreateOrder(ctx, storage.CreateOrderParams{
			PublicCode:     public,
			UserID:         usr.ID,
			Marketplace:    sess.Marketplace,
			HubID:          sess.HubID,
			PickupCodeEnc:  enc,
			PickupCodeHash: hash,
			Status:         orders.New,
		})
		if err == nil {
			b.resetSession(chatID)
			return b.send(chatID, fmt.Sprintf(
				"✅ Заявка %s принята.\n\nЗаберём посылку и сообщим, когда можно будет забрать. Стоимость и адрес пришлём, когда посылка будет у нас.",
				o.PublicCode), b.mainMenu(chatID))
		}

		if errors.Is(err, storage.ErrDuplicateActiveCode) {
			sess.Step = stepCode
			sess.PickupCode = ""
			b.setSession(chatID, sess)
			return b.send(chatID,
				"По этому коду выдачи уже есть активная заявка. Если это ошибка — напишите оператору. Или пришлите другой код.",
				Keyboard{{{Text: btnCancel}}})
		}
		if errors.Is(err, storage.ErrDuplicatePublicCode) {
			lastErr = err
			continue
		}
		return err
	}
	return fmt.Errorf("не удалось подобрать код заявки: %w", lastErr)
}

func (b *Bot) myOrders(ctx context.Context, chatID int64, usr *storage.User) error {
	list, err := b.repo.OrdersByUser(ctx, usr.ID)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return b.send(chatID, "У вас пока нет заявок. Нажмите «🚚 Отправить посылку».", b.mainMenu(chatID))
	}

	var sb strings.Builder
	sb.WriteString("📦 Мои заказы:\n")
	for i, o := range list {
		if i >= 20 {
			sb.WriteString("\nПоказаны последние 20 заявок.")
			break
		}
		sb.WriteString(fmt.Sprintf("\n%s — %s (%s)", o.PublicCode, o.Status.Label(), b.formatTime(o.CreatedAt)))
		sb.WriteString(fmt.Sprintf("\nДетали: /myorder %s", o.PublicCode))
		if o.Status == orders.New {
			sb.WriteString(fmt.Sprintf("\nОтменить: /cancel %s", o.PublicCode))
		}
	}
	return b.send(chatID, sb.String(), b.mainMenu(chatID))
}

func (b *Bot) cancelOrder(ctx context.Context, u Update, code string) error {
	o, err := b.repo.OrderByPublicCode(ctx, strings.ToUpper(strings.TrimSpace(code)))
	if errors.Is(err, storage.ErrNotFound) {
		return b.send(u.ChatID, "Заявка не найдена.", b.mainMenu(u.ChatID))
	}
	if err != nil {
		return err
	}

	actor := "admin"
	if !b.isAdmin(u.UserID) {
		usr, err := b.repo.UserByTelegramID(ctx, u.UserID)
		if err != nil {
			return err
		}
		if o.UserID != usr.ID {
			return b.send(u.ChatID, "Заявка не найдена.", b.mainMenu(u.ChatID))
		}
		actor = "client"
	}

	if o.Status != orders.New {
		return b.send(u.ChatID, fmt.Sprintf("Заявку %s уже нельзя отменить: %s.", o.PublicCode, o.Status.Label()), b.mainMenu(u.ChatID))
	}

	if err := b.repo.UpdateStatus(ctx, o.ID, o.Status, orders.Cancelled, actor, "отмена"); err != nil {
		return err
	}
	return b.send(u.ChatID, fmt.Sprintf("Заявка %s отменена.", o.PublicCode), b.mainMenu(u.ChatID))
}

func (b *Bot) adminQueue(ctx context.Context, u Update) error {
	if !b.isAdmin(u.UserID) {
		return b.send(u.ChatID, "У вас нет доступа к этому разделу.", b.mainMenu(u.ChatID))
	}

	list, err := b.repo.OrdersByStatus(ctx, orders.New)
	if err != nil {
		return err
	}
	problems, err := b.repo.OrdersByStatus(ctx, orders.Problem)
	if err != nil {
		return err
	}
	if len(list) == 0 && len(problems) == 0 {
		return b.send(u.ChatID, "📋 Очередь пуста: новых и проблемных заявок нет.", b.mainMenu(u.ChatID))
	}

	addresses := b.hubAddresses(ctx)

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("📋 Новые заявки: %d\n", len(list)))
	shown := list
	if len(shown) > adminListLimit {
		shown = shown[:adminListLimit]
	}
	for _, o := range shown {
		sb.WriteString(fmt.Sprintf("\n%s · %s · %s · %s",
			o.PublicCode, marketplaceTitle(o.Marketplace), addresses[o.HubID], b.formatTime(o.CreatedAt)))
	}
	if len(list) > adminListLimit {
		sb.WriteString(fmt.Sprintf("\n\nПоказаны первые %d из %d. Старые заявки — через /order КОД.",
			adminListLimit, len(list)))
	}
	if len(problems) > 0 {
		sb.WriteString(fmt.Sprintf("\n\n⚠️ Проблемные: %d — /problems", len(problems)))
	}
	sb.WriteString("\n\nКарточка: /order КОД")
	return b.send(u.ChatID, sb.String(), b.mainMenu(u.ChatID))
}

func (b *Bot) adminProblems(ctx context.Context, u Update) error {
	if !b.isAdmin(u.UserID) {
		return b.send(u.ChatID, "У вас нет доступа к этому разделу.", b.mainMenu(u.ChatID))
	}

	list, err := b.repo.OrdersByStatus(ctx, orders.Problem)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return b.send(u.ChatID, "Проблемных заявок нет.", b.mainMenu(u.ChatID))
	}

	addresses := b.hubAddresses(ctx)
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("⚠️ Проблемные заявки: %d\n", len(list)))
	shown := list
	if len(shown) > adminListLimit {
		shown = shown[:adminListLimit]
	}
	for _, o := range shown {
		sb.WriteString(fmt.Sprintf("\n%s · %s · %s · %s",
			o.PublicCode, marketplaceTitle(o.Marketplace), addresses[o.HubID], b.formatTime(o.CreatedAt)))
	}
	if len(list) > adminListLimit {
		sb.WriteString(fmt.Sprintf("\n\nПоказаны первые %d из %d. Карточка — /order КОД.",
			adminListLimit, len(list)))
	}
	return b.send(u.ChatID, sb.String(), b.mainMenu(u.ChatID))
}

func (b *Bot) hubAddresses(ctx context.Context) map[int64]string {
	hubs, _ := b.repo.Hubs(ctx)
	addresses := make(map[int64]string, len(hubs))
	for _, h := range hubs {
		addresses[h.ID] = h.Address
	}
	return addresses
}

func (b *Bot) adminCard(ctx context.Context, u Update, code string) error {
	if !b.isAdmin(u.UserID) {
		return b.send(u.ChatID, "У вас нет доступа к этому разделу.", b.mainMenu(u.ChatID))
	}

	o, err := b.repo.OrderByPublicCode(ctx, strings.ToUpper(strings.TrimSpace(code)))
	if errors.Is(err, storage.ErrNotFound) {
		return b.send(u.ChatID, "Заявка не найдена.", b.mainMenu(u.ChatID))
	}
	if err != nil {
		return err
	}

	usr, _ := b.repo.UserByID(ctx, o.UserID)
	hub, _ := b.repo.PVZByID(ctx, o.HubID)

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Заявка %s\n\n", o.PublicCode))
	sb.WriteString(fmt.Sprintf("Статус: %s\n", o.Status.Label()))
	sb.WriteString(fmt.Sprintf("Маркетплейс: %s\n", marketplaceTitle(o.Marketplace)))
	sb.WriteString(fmt.Sprintf("Хаб: %s\n", hub.Address))
	sb.WriteString(fmt.Sprintf("Создана: %s\n", b.formatTime(o.CreatedAt)))
	if usr != nil {
		sb.WriteString(fmt.Sprintf("Клиент: %s, %s\n", usr.Name, usr.Phone))
	}
	if o.Category != "" {
		if price, ok := pricing.Price(o.Category); ok {
			sb.WriteString(fmt.Sprintf("Категория: %s, %s\n", o.Category, formatMoney(price)))
		}
	}
	if events, err := b.repo.Events(ctx, o.ID); err == nil && len(events) > 0 {
		last := events[len(events)-1]
		if last.Comment != "" {
			sb.WriteString(fmt.Sprintf("Последнее событие: %s — %s\n",
				orders.Status(last.ToStatus).Label(), last.Comment))
		}
	}
	sb.WriteString("\nКод выдачи не показываем в целях безопасности.")
	return b.send(u.ChatID, sb.String(), b.mainMenu(u.ChatID))
}

func (b *Bot) myOrderCard(ctx context.Context, u Update, code string) error {
	o, err := b.repo.OrderByPublicCode(ctx, strings.ToUpper(strings.TrimSpace(code)))
	if errors.Is(err, storage.ErrNotFound) {
		return b.send(u.ChatID, "Заявка не найдена.", b.mainMenu(u.ChatID))
	}
	if err != nil {
		return err
	}

	usr, err := b.repo.UserByTelegramID(ctx, u.UserID)
	if err != nil {
		return err
	}
	if !b.isAdmin(u.UserID) && o.UserID != usr.ID {
		return b.send(u.ChatID, "Заявка не найдена.", b.mainMenu(u.ChatID))
	}

	hub, _ := b.repo.PVZByID(ctx, o.HubID)
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Заявка %s\n\n", o.PublicCode))
	sb.WriteString(fmt.Sprintf("Статус: %s\n", o.Status.Label()))
	sb.WriteString(fmt.Sprintf("Маркетплейс: %s\n", marketplaceTitle(o.Marketplace)))
	sb.WriteString(fmt.Sprintf("Хаб: %s\n", hub.Address))
	sb.WriteString(fmt.Sprintf("Создана: %s\n", b.formatTime(o.CreatedAt)))
	if o.MarketplaceOrderNo != "" {
		sb.WriteString(fmt.Sprintf("Номер заказа: %s\n", o.MarketplaceOrderNo))
	}
	if o.Category != "" {
		if price, ok := pricing.Price(o.Category); ok {
			sb.WriteString(fmt.Sprintf("Категория: %s, %s\n", o.Category, formatMoney(price)))
		}
	}
	if events, err := b.repo.Events(ctx, o.ID); err == nil && len(events) > 0 {
		sb.WriteString("\nИстория:")
		for _, e := range events {
			sb.WriteString(fmt.Sprintf("\n%s — %s", b.formatTime(e.CreatedAt), orders.Status(e.ToStatus).Label()))
			if e.Comment != "" {
				sb.WriteString(": " + e.Comment)
			}
		}
	}
	return b.send(u.ChatID, sb.String(), b.mainMenu(u.ChatID))
}

func (b *Bot) adminProblem(ctx context.Context, u Update, code, comment string) error {
	if !b.isAdmin(u.UserID) {
		return b.send(u.ChatID, "У вас нет доступа к этому разделу.", b.mainMenu(u.ChatID))
	}

	o, err := b.repo.OrderByPublicCode(ctx, strings.ToUpper(strings.TrimSpace(code)))
	if errors.Is(err, storage.ErrNotFound) {
		return b.send(u.ChatID, "Заявка не найдена.", b.mainMenu(u.ChatID))
	}
	if err != nil {
		return err
	}

	if !orders.CanTransition(o.Status, orders.Problem) {
		return b.send(u.ChatID, fmt.Sprintf("Нельзя отметить проблему у заявки в статусе «%s».", o.Status.Label()), b.mainMenu(u.ChatID))
	}
	if err := b.repo.UpdateStatus(ctx, o.ID, o.Status, orders.Problem, "admin", comment); err != nil {
		return err
	}
	return b.send(u.ChatID, fmt.Sprintf("Заявка %s отмечена как проблемная.", o.PublicCode), b.mainMenu(u.ChatID))
}

func (b *Bot) localPVZ(ctx context.Context, chatID int64) error {
	pvz, err := b.repo.LocalPVZ(ctx)
	if err != nil {
		return err
	}
	text := fmt.Sprintf("📍 Наш ПВЗ\n\nг. %s, %s\nЧасы: %s\n\nЗабрать посылку может получатель по коду заявки.", pvz.City, pvz.Address, pvz.Hours)
	return b.send(chatID, text, b.mainMenu(chatID))
}

func (b *Bot) howItWorks(ctx context.Context, chatID int64) error {
	hubs, err := b.repo.Hubs(ctx)
	if err != nil {
		return err
	}
	var sb strings.Builder
	sb.WriteString("❓ Как это работает\n\n")
	sb.WriteString("1. Оформите заказ на Ozon или Wildberries.\n")
	sb.WriteString("2. Укажите адрес доставки — один из наших хабов в г. M:\n")
	for _, hub := range hubs {
		sb.WriteString(fmt.Sprintf("• %s\n", hub.Address))
	}
	sb.WriteString("3. Дождитесь, пока посылка приедет в хаб.\n")
	sb.WriteString("4. Пришлите нам код выдачи из приложения.\n")
	sb.WriteString("5. Мы заберём посылку и сообщим, когда можно будет забрать её в г. N.\n\n")
	sb.WriteString("Оплата при получении: наличные или перевод.")
	return b.send(chatID, sb.String(), b.mainMenu(chatID))
}

func (b *Bot) formatTime(t time.Time) string {
	return t.In(b.loc).Format("02.01 15:04")
}

func marketplaceTitle(code string) string {
	switch code {
	case "ozon":
		return "Ozon"
	case "wb":
		return "Wildberries"
	}
	return code
}

func formatMoney(kopecks int64) string {
	return fmt.Sprintf("%d ₽", kopecks/100)
}

func pricingText() string {
	var sb strings.Builder
	sb.WriteString("💰 Стоимость доставки\n\n")
	for _, c := range pricing.All() {
		sb.WriteString(fmt.Sprintf("%s — %s: до %d×%d×%d см — %s\n",
			c.Code, c.Title, c.MaxLength, c.MaxWidth, c.MaxHeight, formatMoney(c.PriceKopecks)))
		sb.WriteString(fmt.Sprintf("Примеры: %s\n\n", c.Examples))
	}
	sb.WriteString("Крупнее XL или тяжелее 30 кг — индивидуально: согласуем с вами до отправки.")
	return sb.String()
}

const prohibitedText = `🚫 Что не возим

- никотин: вейпы, стики, жидкости, снюс;
- алкоголь;
- лекарства;
- энергетики;
- скоропортящиеся продукты;
- живые животные и растения;
- оружие и боеприпасы;
- наркотики;
- химикаты, яды, газовые баллоны.

Если сомневаетесь — напишите оператору до отправки.`
