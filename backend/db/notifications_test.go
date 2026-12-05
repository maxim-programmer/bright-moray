package db

import (
	"auction/model"
	"context"
	"testing"
)

func TestBidNotificationsGrouped(t *testing.T) {
	q, ctx := testQueries(t), context.Background()
	seller, a, b, c := newUser(t, q, 9001), newUser(t, q, 9001), newUser(t, q, 9001), newUser(t, q, 9001)
	lot := newFinishedLot(t, q, seller.ID, "30 seconds", nil)
	// антиснайп с окном в сутки: каждая ставка продлевает аукцион на минуту
	if _, err := q.db.ExecContext(ctx, `UPDATE lots SET anti_snipe_window_sec = 86400, anti_snipe_extend_sec = 60 WHERE id = $1`, lot); err != nil {
		t.Fatal(err)
	}

	bid := func(uid int64, amount int) PlacedBid {
		t.Helper()
		res, err := q.PlaceBid(ctx, lot, uid, amount)
		if err != nil {
			t.Fatalf("ставка %d: %v", amount, err)
		}
		return res
	}
	if res := bid(a.ID, 100); len(res.Notes) != 0 { // первая ставка: перебивать некого, других участников нет
		t.Fatalf("первая ставка: %+v", res.Notes)
	}
	res := bid(b.ID, 110)
	if len(res.Notes) != 1 || res.Notes[0].UserID != a.ID || res.Notes[0].Type != model.NoteOutbid {
		t.Fatalf("A должен узнать, что его перебили: %+v", res.Notes)
	}
	// C перебивает B: B — «перебили», A — «аукцион продлён»
	res = bid(c.ID, 120)
	got := map[int64]string{}
	for _, n := range res.Notes {
		got[n.UserID] = n.Type
	}
	if got[b.ID] != model.NoteOutbid || got[a.ID] != model.NoteExtended || len(got) != 2 {
		t.Fatalf("уведомления после третьей ставки: %+v", res.Notes)
	}
	// A перебивает C, затем B перебивает A, A снова — серия «перебили» у A сливается в одно уведомление
	bid(a.ID, 130)
	bid(b.ID, 140)
	bid(a.ID, 150)
	bid(b.ID, 160)
	page, err := q.ListNotifications(ctx, a.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	outbid := 0
	for _, n := range page.Notifications {
		if n.Type == model.NoteOutbid {
			outbid++
			if n.Count != 3 || n.LotID == nil || *n.LotID != lot {
				t.Errorf("группа «перебили»: %+v", n)
			}
		}
	}
	if outbid != 1 {
		t.Fatalf("у A должно быть одно уведомление «перебили», got %d: %+v", outbid, page.Notifications)
	}

	// после прочтения новая ставка создаёт новое уведомление, а не дописывает прочитанное
	if _, _, err := q.MarkAllNotificationsRead(ctx, a.ID, lot); err != nil {
		t.Fatal(err)
	}
	if n, _ := q.UnreadNotifications(ctx, a.ID); n != 0 {
		t.Fatalf("после «прочитать все» непрочитанных 0, got %d", n)
	}
	bid(a.ID, 170)
	bid(b.ID, 180)
	if n, _ := q.UnreadNotifications(ctx, a.ID); n != 1 {
		t.Fatalf("новое уведомление после прочтения: unread = %d", n)
	}
}

func TestNotificationSettingsAndRead(t *testing.T) {
	q, ctx := testQueries(t), context.Background()
	u, other := newUser(t, q, 9001), newUser(t, q, 9001)

	off, err := q.SetNotificationsOff(ctx, u.ID, []string{model.NoteOutbid, "nope", model.NoteAccountFrozen, model.NoteOutbid})
	if err != nil || len(off) != 1 || off[0] != model.NoteOutbid {
		t.Fatalf("настройки: %v, %v", off, err)
	}
	if got, err := q.NotificationsOff(ctx, u.ID); err != nil || len(got) != 1 || got[0] != model.NoteOutbid {
		t.Fatalf("чтение настроек: %v, %v", got, err)
	}
	// отключённый тип не создаётся, обязательный — всегда
	notes, err := q.Notify(ctx,
		NewNotification{UserID: u.ID, Type: model.NoteOutbid, Title: "x"},
		NewNotification{UserID: u.ID, Type: model.NoteAccountFrozen, Title: "Аккаунт заморожен"})
	if err != nil || len(notes) != 1 || notes[0].Type != model.NoteAccountFrozen {
		t.Fatalf("Notify: %+v, %v", notes, err)
	}
	id := notes[0].ID
	// чужое уведомление прочитать нельзя
	if _, err := q.MarkNotificationRead(ctx, other.ID, id); err != ErrNotFound {
		t.Fatalf("чужое уведомление: %v", err)
	}
	if n, err := q.MarkNotificationRead(ctx, u.ID, id); err != nil || n != 0 {
		t.Fatalf("прочитать: %d, %v", n, err)
	}
	// повторно — без ошибки
	if _, err := q.MarkNotificationRead(ctx, u.ID, id); err != nil {
		t.Fatalf("повторное прочтение: %v", err)
	}
	page, err := q.ListNotifications(ctx, u.ID, 0, 0)
	if err != nil || len(page.Notifications) != 1 || !page.Notifications[0].Read || page.Unread != 0 {
		t.Fatalf("список: %+v, %v", page, err)
	}
}
