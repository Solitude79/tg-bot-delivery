package storage

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"tg-bot-delivery/internal/orders"
)

func newTestRepo(t *testing.T) *Repo {
	t.Helper()
	repo, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := repo.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return repo
}

func mustUser(t *testing.T, repo *Repo) *User {
	t.Helper()
	u, err := repo.CreateUser(context.Background(), 1001, "Иван", "+79990000000")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	return u
}

func TestSeedData(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	hubs, err := repo.Hubs(ctx)
	if err != nil {
		t.Fatalf("Hubs: %v", err)
	}
	if len(hubs) != 2 {
		t.Fatalf("Hubs count = %d, want 2", len(hubs))
	}
	if hubs[0].Address == "" || hubs[0].Kind != "hub" {
		t.Errorf("unexpected hub: %+v", hubs[0])
	}

	local, err := repo.LocalPVZ(ctx)
	if err != nil {
		t.Fatalf("LocalPVZ: %v", err)
	}
	if local.Address != "ул. Сталина, 60" {
		t.Errorf("local address = %q", local.Address)
	}
	if local.Hours != "10:00–19:00" {
		t.Errorf("local hours = %q", local.Hours)
	}

	days, err := repo.Setting(ctx, "storage_days")
	if err != nil {
		t.Fatalf("Setting: %v", err)
	}
	if days != "14" {
		t.Errorf("storage_days = %q, want 14", days)
	}
}

func TestUsers(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	u := mustUser(t, repo)
	if u.ID == 0 || u.Role != "client" {
		t.Fatalf("unexpected user: %+v", u)
	}

	got, err := repo.UserByTelegramID(ctx, 1001)
	if err != nil {
		t.Fatalf("UserByTelegramID: %v", err)
	}
	if got.Name != "Иван" || got.Phone != "+79990000000" {
		t.Errorf("got %+v", got)
	}

	if _, err := repo.CreateUser(ctx, 1001, "Другой", "+7000"); !errors.Is(err, ErrConflict) {
		t.Errorf("duplicate CreateUser error = %v, want ErrConflict", err)
	}

	if _, err := repo.UserByTelegramID(ctx, 9999); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing UserByTelegramID error = %v, want ErrNotFound", err)
	}
}

func TestCreateOrderAndEvents(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	u := mustUser(t, repo)
	hubs, _ := repo.Hubs(ctx)

	params := CreateOrderParams{
		PublicCode:         "ABC234",
		UserID:             u.ID,
		Marketplace:        "ozon",
		HubID:              hubs[0].ID,
		MarketplaceOrderNo: "123-456",
		PickupCodeEnc:      "enc",
		PickupCodeHash:     "hash-1",
		Status:             orders.New,
	}

	o, err := repo.CreateOrder(ctx, params)
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if o.PublicCode != "ABC234" || o.Status != orders.New {
		t.Fatalf("unexpected order: %+v", o)
	}

	got, err := repo.OrderByPublicCode(ctx, "ABC234")
	if err != nil {
		t.Fatalf("OrderByPublicCode: %v", err)
	}
	if got.ID != o.ID {
		t.Errorf("got id %d, want %d", got.ID, o.ID)
	}

	list, err := repo.OrdersByUser(ctx, u.ID)
	if err != nil {
		t.Fatalf("OrdersByUser: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("OrdersByUser len = %d, want 1", len(list))
	}

	events, err := repo.Events(ctx, o.ID)
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	if len(events) != 1 || events[0].ToStatus != string(orders.New) {
		t.Errorf("events = %+v", events)
	}

	if _, err := repo.CreateOrder(ctx, params); !errors.Is(err, ErrDuplicateActiveCode) {
		t.Errorf("duplicate active code error = %v, want ErrDuplicateActiveCode", err)
	}

	if err := repo.UpdateStatus(ctx, o.ID, orders.New, orders.Cancelled, "client", "передумал"); err != nil {
		t.Fatalf("UpdateStatus: %v", err)
	}

	after, _ := repo.OrderByPublicCode(ctx, "ABC234")
	if after.Status != orders.Cancelled {
		t.Errorf("status = %q, want cancelled", after.Status)
	}

	events, _ = repo.Events(ctx, o.ID)
	if len(events) != 2 {
		t.Fatalf("events after cancel = %d, want 2", len(events))
	}
	if events[1].Comment != "передумал" {
		t.Errorf("event comment = %q", events[1].Comment)
	}

	// После отмены тот же код выдачи можно использовать снова.
	params.PublicCode = "XYZ789"
	if _, err := repo.CreateOrder(ctx, params); err != nil {
		t.Errorf("CreateOrder after cancel: %v", err)
	}
}

func TestUpdateStatusRejectsInvalidTransition(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	u := mustUser(t, repo)
	hubs, _ := repo.Hubs(ctx)

	o, err := repo.CreateOrder(ctx, CreateOrderParams{
		PublicCode:     "QWE123",
		UserID:         u.ID,
		Marketplace:    "wb",
		HubID:          hubs[0].ID,
		PickupCodeEnc:  "enc",
		PickupCodeHash: "hash-2",
		Status:         orders.New,
	})
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}

	if err := repo.UpdateStatus(ctx, o.ID, orders.New, orders.Issued, "admin", ""); err == nil {
		t.Fatal("UpdateStatus new -> issued: expected error")
	}

	after, _ := repo.OrderByPublicCode(ctx, "QWE123")
	if after.Status != orders.New {
		t.Errorf("status changed to %q, want new", after.Status)
	}

	if err := repo.UpdateStatus(ctx, o.ID, orders.Ready, orders.Issued, "admin", ""); err == nil {
		t.Fatal("UpdateStatus with wrong from-status: expected error")
	}
}

func TestOrdersByStatus(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	u := mustUser(t, repo)
	hubs, _ := repo.Hubs(ctx)

	for i, code := range []string{"AAA111", "BBB222"} {
		_, err := repo.CreateOrder(ctx, CreateOrderParams{
			PublicCode:     code,
			UserID:         u.ID,
			Marketplace:    "ozon",
			HubID:          hubs[0].ID,
			PickupCodeEnc:  "enc",
			PickupCodeHash: "hash-" + string(rune('a'+i)),
			Status:         orders.New,
		})
		if err != nil {
			t.Fatalf("CreateOrder %s: %v", code, err)
		}
	}

	list, err := repo.OrdersByStatus(ctx, orders.New)
	if err != nil {
		t.Fatalf("OrdersByStatus: %v", err)
	}
	if len(list) != 2 {
		t.Errorf("OrdersByStatus(new) len = %d, want 2", len(list))
	}
}
