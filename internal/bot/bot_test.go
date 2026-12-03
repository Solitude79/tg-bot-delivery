package bot

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tg-bot-delivery/internal/codes"
	"tg-bot-delivery/internal/orders"
	"tg-bot-delivery/internal/storage"
)

type sentMessage struct {
	ChatID   int64
	Text     string
	Keyboard Keyboard
}

type fakeMessenger struct {
	messages []sentMessage
}

func (f *fakeMessenger) Send(chatID int64, text string, keyboard Keyboard) error {
	f.messages = append(f.messages, sentMessage{ChatID: chatID, Text: text, Keyboard: keyboard})
	return nil
}

func (f *fakeMessenger) last() sentMessage {
	if len(f.messages) == 0 {
		return sentMessage{}
	}
	return f.messages[len(f.messages)-1]
}

func (f *fakeMessenger) reset() {
	f.messages = nil
}

type fixture struct {
	bot  *Bot
	repo *storage.Repo
	msg  *fakeMessenger
}

func newFixture(t *testing.T) *fixture {
	t.Helper()

	repo, err := storage.Open(filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = repo.Close() })

	msg := &fakeMessenger{}
	b := New(repo, msg, Options{
		SecretKey: []byte("0123456789abcdef0123456789abcdef"),
		AdminIDs:  map[int64]bool{999: true},
		Location:  time.UTC,
	})
	b.now = func() time.Time { return time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC) }

	return &fixture{bot: b, repo: repo, msg: msg}
}

func (f *fixture) send(t *testing.T, chatID, userID int64, text string) {
	t.Helper()
	if err := f.bot.Handle(context.Background(), Update{
		ChatID:   chatID,
		UserID:   userID,
		UserName: "Тест",
		Text:     text,
	}); err != nil {
		t.Fatalf("Handle(%q): %v", text, err)
	}
}

func (f *fixture) register(t *testing.T, chatID, userID int64, phone string) *storage.User {
	t.Helper()
	u, err := f.repo.CreateUser(context.Background(), userID, "Клиент", phone)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	return u
}

func (f *fixture) createOrder(t *testing.T, userID int64, pickupCode string) *storage.Order {
	t.Helper()
	hubs, err := f.repo.Hubs(context.Background())
	if err != nil {
		t.Fatalf("Hubs: %v", err)
	}
	hash := codes.HashCode(f.bot.key, pickupCode)
	o, err := f.repo.CreateOrder(context.Background(), storage.CreateOrderParams{
		PublicCode:     "OLD234",
		UserID:         userID,
		Marketplace:    "ozon",
		HubID:          hubs[0].ID,
		PickupCodeEnc:  "enc",
		PickupCodeHash: hash,
		Status:         orders.New,
	})
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	return o
}

func TestStartNewUserAsksName(t *testing.T) {
	f := newFixture(t)
	f.send(t, 10, 10, "/start")

	last := f.msg.last()
	if !strings.Contains(last.Text, "Как вас зовут") {
		t.Errorf("text = %q, want name question", last.Text)
	}
}

func TestRegistrationFlow(t *testing.T) {
	f := newFixture(t)
	f.send(t, 10, 10, "/start")
	f.send(t, 10, 10, "Иван")
	f.send(t, 10, 10, "")

	if !strings.Contains(f.msg.messages[len(f.msg.messages)-2].Text, "телефон") {
		t.Errorf("expected phone question, got %q", f.msg.messages[len(f.msg.messages)-2].Text)
	}

	f.msg.reset()
	if err := f.bot.Handle(context.Background(), Update{
		ChatID:   10,
		UserID:   10,
		UserName: "Иван",
		Phone:    "+7 999 000-00-00",
	}); err != nil {
		t.Fatalf("Handle contact: %v", err)
	}

	if !strings.Contains(f.msg.last().Text, "Главное меню") {
		t.Errorf("after registration text = %q, want main menu", f.msg.last().Text)
	}

	u, err := f.repo.UserByTelegramID(context.Background(), 10)
	if err != nil {
		t.Fatalf("UserByTelegramID: %v", err)
	}
	if u.Name != "Иван" || u.Phone != "+7 999 000-00-00" {
		t.Errorf("user = %+v", u)
	}
}

func TestRegistrationRejectsBadPhone(t *testing.T) {
	f := newFixture(t)
	f.send(t, 10, 10, "/start")
	f.send(t, 10, 10, "Иван")
	f.send(t, 10, 10, "abc")

	if !strings.Contains(f.msg.last().Text, "телефон") {
		t.Errorf("text = %q, want repeated phone question", f.msg.last().Text)
	}
	if _, err := f.repo.UserByTelegramID(context.Background(), 10); err == nil {
		t.Error("user must not be created with invalid phone")
	}
}

func TestInfoScreens(t *testing.T) {
	f := newFixture(t)
	f.register(t, 10, 10, "+79990000000")
	f.send(t, 10, 10, "/start")

	cases := []struct {
		button string
		want   []string
	}{
		{btnPrice, []string{"150 ₽", "250 ₽", "500 ₽", "700 ₽"}},
		{btnProhibited, []string{"вейпы", "алкоголь", "лекарства"}},
		{btnPVZ, []string{"Сталина, 60", "10:00–19:00"}},
		{btnHow, []string{"Ленина, 120", "Московская, 30"}},
	}
	for _, tc := range cases {
		f.send(t, 10, 10, tc.button)
		last := f.msg.last().Text
		for _, want := range tc.want {
			if !strings.Contains(last, want) {
				t.Errorf("%s: text %q does not contain %q", tc.button, last, want)
			}
		}
	}
}

func TestOrderWizardCreatesOrder(t *testing.T) {
	f := newFixture(t)
	u := f.register(t, 10, 10, "+79990000000")
	f.bot.newPublicCode = func() (string, error) { return "K7F3Q2", nil }

	f.send(t, 10, 10, btnOrder)
	if !strings.Contains(f.msg.last().Text, "маркетплейс") {
		t.Fatalf("text = %q, want marketplace step", f.msg.last().Text)
	}

	f.send(t, 10, 10, "Ozon")
	hubs, _ := f.repo.Hubs(context.Background())
	if !strings.Contains(f.msg.last().Text, "хаб") {
		t.Fatalf("text = %q, want hub step", f.msg.last().Text)
	}

	f.send(t, 10, 10, hubs[1].Address)
	if !strings.Contains(f.msg.last().Text, "код выдачи") {
		t.Fatalf("text = %q, want code step", f.msg.last().Text)
	}

	f.send(t, 10, 10, "1234")
	if !strings.Contains(f.msg.last().Text, "Всё верно") {
		t.Fatalf("text = %q, want confirmation", f.msg.last().Text)
	}

	f.send(t, 10, 10, btnYes)
	last := f.msg.last().Text
	if !strings.Contains(last, "K7F3Q2") || !strings.Contains(last, "сообщим") {
		t.Errorf("accepted text = %q", last)
	}

	o, err := f.repo.OrderByPublicCode(context.Background(), "K7F3Q2")
	if err != nil {
		t.Fatalf("OrderByPublicCode: %v", err)
	}
	if o.UserID != u.ID || o.Status != orders.New || o.Marketplace != "ozon" || o.HubID != hubs[1].ID {
		t.Errorf("order = %+v", o)
	}
	if o.PickupCodeEnc == "1234" || o.PickupCodeEnc == "" {
		t.Error("pickup code is not encrypted")
	}
	if o.PickupCodeHash != codes.HashCode(f.bot.key, "1234") {
		t.Error("pickup code hash mismatch")
	}
	plain, err := codes.Decrypt(f.bot.key, o.PickupCodeEnc)
	if err != nil || string(plain) != "1234" {
		t.Errorf("Decrypt = %q, %v", plain, err)
	}
}

func TestOrderWizardRejectsDuplicateCode(t *testing.T) {
	f := newFixture(t)
	u := f.register(t, 10, 10, "+79990000000")
	f.createOrder(t, u.ID, "1234")

	f.send(t, 10, 10, btnOrder)
	f.send(t, 10, 10, "Wildberries")
	hubs, _ := f.repo.Hubs(context.Background())
	f.send(t, 10, 10, hubs[0].Address)
	f.send(t, 10, 10, "1234")
	f.send(t, 10, 10, btnYes)

	if !strings.Contains(f.msg.last().Text, "уже есть") {
		t.Errorf("text = %q, want duplicate warning", f.msg.last().Text)
	}

	list, _ := f.repo.OrdersByUser(context.Background(), u.ID)
	if len(list) != 1 {
		t.Errorf("orders count = %d, want 1", len(list))
	}
}

func TestOrderWizardRejectsBadCode(t *testing.T) {
	f := newFixture(t)
	f.register(t, 10, 10, "+79990000000")

	f.send(t, 10, 10, btnOrder)
	f.send(t, 10, 10, "Ozon")
	hubs, _ := f.repo.Hubs(context.Background())
	f.send(t, 10, 10, hubs[0].Address)
	f.send(t, 10, 10, "x")

	if !strings.Contains(f.msg.last().Text, "код выдачи") {
		t.Errorf("text = %q, want code step again", f.msg.last().Text)
	}
}

func TestMyOrdersAndCancel(t *testing.T) {
	f := newFixture(t)
	u := f.register(t, 10, 10, "+79990000000")
	o := f.createOrder(t, u.ID, "1234")

	f.send(t, 10, 10, btnMyOrders)
	if !strings.Contains(f.msg.last().Text, o.PublicCode) {
		t.Errorf("text = %q, want order code", f.msg.last().Text)
	}

	f.send(t, 10, 10, "/cancel "+o.PublicCode)
	if !strings.Contains(f.msg.last().Text, "отменена") {
		t.Errorf("text = %q, want cancellation", f.msg.last().Text)
	}

	after, _ := f.repo.OrderByPublicCode(context.Background(), o.PublicCode)
	if after.Status != orders.Cancelled {
		t.Errorf("status = %q, want cancelled", after.Status)
	}
}

func TestClientCannotCancelOtherOrder(t *testing.T) {
	f := newFixture(t)
	owner := f.register(t, 20, 20, "+79990000001")
	o := f.createOrder(t, owner.ID, "1234")
	f.register(t, 10, 10, "+79990000000")

	f.send(t, 10, 10, "/cancel "+o.PublicCode)
	if !strings.Contains(f.msg.last().Text, "не найдена") {
		t.Errorf("text = %q, want not found", f.msg.last().Text)
	}

	after, _ := f.repo.OrderByPublicCode(context.Background(), o.PublicCode)
	if after.Status != orders.New {
		t.Errorf("status = %q, want new", after.Status)
	}
}

func TestAdminQueue(t *testing.T) {
	f := newFixture(t)
	u := f.register(t, 20, 20, "+79990000001")
	o := f.createOrder(t, u.ID, "1234")

	f.register(t, 10, 10, "+79990000000")
	f.send(t, 10, 10, "/admin")
	if !strings.Contains(f.msg.last().Text, "нет доступа") {
		t.Errorf("client /admin text = %q", f.msg.last().Text)
	}

	f.send(t, 999, 999, "/admin")
	if !strings.Contains(f.msg.last().Text, o.PublicCode) {
		t.Errorf("admin queue text = %q, want order code", f.msg.last().Text)
	}

	f.send(t, 999, 999, "/order "+o.PublicCode)
	card := f.msg.last().Text
	if !strings.Contains(card, "Ozon") || !strings.Contains(card, "+79990000001") {
		t.Errorf("card = %q", card)
	}
	if strings.Contains(card, "1234") {
		t.Errorf("card leaks pickup code: %q", card)
	}
}

func TestGroupChatRejected(t *testing.T) {
	f := newFixture(t)
	f.send(t, -100500, 10, "/start")

	if !strings.Contains(f.msg.last().Text, "личном чате") {
		t.Errorf("text = %q, want private-chat warning", f.msg.last().Text)
	}
	if _, err := f.repo.UserByTelegramID(context.Background(), 10); err == nil {
		t.Error("user must not be registered from a group chat")
	}
}

func TestAdminQueueIsCapped(t *testing.T) {
	f := newFixture(t)
	u := f.register(t, 20, 20, "+79990000001")
	hubs, _ := f.repo.Hubs(context.Background())

	var lastCode string
	for i := 0; i < 25; i++ {
		lastCode = fmt.Sprintf("Q%05d", i)
		if _, err := f.repo.CreateOrder(context.Background(), storage.CreateOrderParams{
			PublicCode:     lastCode,
			UserID:         u.ID,
			Marketplace:    "ozon",
			HubID:          hubs[0].ID,
			PickupCodeEnc:  "enc",
			PickupCodeHash: codes.HashCode(f.bot.key, fmt.Sprintf("pickup-%d", i)),
			Status:         orders.New,
		}); err != nil {
			t.Fatalf("CreateOrder %d: %v", i, err)
		}
	}

	f.send(t, 999, 999, "/admin")
	text := f.msg.last().Text
	if !strings.Contains(text, "25") {
		t.Errorf("text = %q, want total 25", text)
	}
	if !strings.Contains(text, "первые 20") {
		t.Errorf("text = %q, want truncation notice", text)
	}
	if strings.Contains(text, lastCode) {
		t.Errorf("text contains last order %q, want only first 20", lastCode)
	}
}

func TestProblemIsVisibleToAdmin(t *testing.T) {
	f := newFixture(t)
	u := f.register(t, 20, 20, "+79990000001")
	o := f.createOrder(t, u.ID, "1234")

	f.send(t, 999, 999, "/problem "+o.PublicCode+" посылка повреждена")
	if !strings.Contains(f.msg.last().Text, "проблемная") {
		t.Errorf("text = %q, want problem confirmation", f.msg.last().Text)
	}

	f.send(t, 999, 999, "/order "+o.PublicCode)
	if !strings.Contains(f.msg.last().Text, "посылка повреждена") {
		t.Errorf("card = %q, want problem reason", f.msg.last().Text)
	}

	f.send(t, 999, 999, "/problems")
	if !strings.Contains(f.msg.last().Text, o.PublicCode) {
		t.Errorf("problems = %q, want order code", f.msg.last().Text)
	}
}

func TestMyOrderDetails(t *testing.T) {
	f := newFixture(t)
	u := f.register(t, 10, 10, "+79990000000")
	o := f.createOrder(t, u.ID, "1234")
	hubs, _ := f.repo.Hubs(context.Background())

	f.send(t, 10, 10, "/myorder "+o.PublicCode)
	text := f.msg.last().Text
	for _, want := range []string{o.PublicCode, "Ozon", hubs[0].Address, "Заявка принята"} {
		if !strings.Contains(text, want) {
			t.Errorf("details %q do not contain %q", text, want)
		}
	}

	f.register(t, 20, 20, "+79990000001")
	f.send(t, 20, 20, "/myorder "+o.PublicCode)
	if !strings.Contains(f.msg.last().Text, "не найдена") {
		t.Errorf("other user's details = %q, want not found", f.msg.last().Text)
	}
}

func TestAdminProblem(t *testing.T) {
	f := newFixture(t)
	u := f.register(t, 20, 20, "+79990000001")
	o := f.createOrder(t, u.ID, "1234")

	f.send(t, 999, 999, "/problem "+o.PublicCode+" посылка повреждена")
	after, _ := f.repo.OrderByPublicCode(context.Background(), o.PublicCode)
	if after.Status != orders.Problem {
		t.Errorf("status = %q, want problem", after.Status)
	}
}
