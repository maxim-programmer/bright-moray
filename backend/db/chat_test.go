package db

import (
	"auction/model"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// Интеграционные тесты чата работают с настоящим PostgreSQL и пропускаются, если не задан
// TEST_DATABASE_URL (например, postgres://user:pass@localhost:5432/auction_test?sslmode=disable).
// Миграции применяются автоматически; тесты создают пользователей с уникальными именами и ничего не удаляют.

var testSeq atomic.Int64

func testQueries(t *testing.T) *Queries {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}
	sqlDB, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	q := New(sqlDB)
	ctx := context.Background()
	if err := q.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDB.ExecContext(ctx,
		`INSERT INTO dorms (id, name) VALUES (9001, 'Тест-1'), (9002, 'Тест-2') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	return q
}

func newUser(t *testing.T, q *Queries, dorm int16) model.User {
	t.Helper()
	n := testSeq.Add(1)
	u, err := q.CreateUser(context.Background(), fmt.Sprintf("t%d_%d", time.Now().UnixNano(), n), "hash", dorm)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func apiCode(err error) string {
	var ae *model.APIError
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

func TestChatSendReadUnread(t *testing.T) {
	q, ctx := testQueries(t), context.Background()
	a, b := newUser(t, q, 9001), newUser(t, q, 9001)

	d, err := q.OpenChatDialog(ctx, a.ID, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.LastMessage != nil || d.Peer.ID != b.ID {
		t.Fatalf("новый диалог должен быть пустым, собеседник %d: %+v", b.ID, d)
	}
	if list, _ := q.ChatDialogs(ctx, a.ID); len(list) != 0 {
		t.Fatalf("пустой диалог не должен попадать в список, got %d", len(list))
	}
	d2, err := q.OpenChatDialog(ctx, b.ID, a.ID)
	if err != nil || d2.ID != d.ID {
		t.Fatalf("диалог пары должен быть один: %v, %d vs %d", err, d2.ID, d.ID)
	}

	m1, err := q.SendChatMessage(ctx, a.ID, d.ID, "привет")
	if err != nil {
		t.Fatal(err)
	}
	if m1.Users != [2]int64{min(a.ID, b.ID), max(a.ID, b.ID)} {
		t.Errorf("участники: %v", m1.Users)
	}
	if _, err := q.SendChatMessage(ctx, a.ID, d.ID, "как дела?"); err != nil {
		t.Fatal(err)
	}

	if n, _ := q.ChatUnread(ctx, b.ID); n != 2 {
		t.Errorf("у получателя 2 непрочитанных, got %d", n)
	}
	if n, _ := q.ChatUnread(ctx, a.ID); n != 0 {
		t.Errorf("свои сообщения не считаются непрочитанными, got %d", n)
	}
	list, err := q.ChatDialogs(ctx, b.ID)
	if err != nil || len(list) != 1 || list[0].Unread != 2 || list[0].LastMessage == nil || list[0].LastMessage.Body != "как дела?" {
		t.Fatalf("список диалогов получателя: %+v, %v", list, err)
	}

	// собеседник читает только первое сообщение
	res, err := q.MarkChatRead(ctx, b.ID, d.ID, m1.Message.ID)
	if err != nil || !res.Changed || res.ReadID != m1.Message.ID || res.DialogUnread != 1 || res.Unread != 1 || res.PeerID != a.ID {
		t.Fatalf("MarkChatRead(upTo): %+v, %v", res, err)
	}
	// повтор с меньшим upTo ничего не меняет
	if res, _ = q.MarkChatRead(ctx, b.ID, d.ID, 1); res.Changed || res.ReadID != m1.Message.ID {
		t.Errorf("отметка не должна уменьшаться: %+v", res)
	}
	// «прочитано» видно автору
	hist, err := q.ChatMessages(ctx, a.ID, d.ID, 0, 0)
	if err != nil || hist.PeerReadID != m1.Message.ID || len(hist.Messages) != 2 {
		t.Fatalf("история автора: %+v, %v", hist, err)
	}
	// upTo = 0 — прочитать всё
	if res, _ = q.MarkChatRead(ctx, b.ID, d.ID, 0); !res.Changed || res.DialogUnread != 0 || res.Unread != 0 {
		t.Errorf("MarkChatRead(0): %+v", res)
	}
	// чужой диалог
	c := newUser(t, q, 9001)
	if _, err := q.MarkChatRead(ctx, c.ID, d.ID, 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("посторонний читает диалог: %v", err)
	}
	if _, err := q.ChatMessages(ctx, c.ID, d.ID, 0, 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("посторонний видит историю: %v", err)
	}
	if _, err := q.ChatDialog(ctx, c.ID, d.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("посторонний видит диалог: %v", err)
	}
}

func TestChatHistoryPaging(t *testing.T) {
	q, ctx := testQueries(t), context.Background()
	a, b := newUser(t, q, 9001), newUser(t, q, 9001)
	d, err := q.OpenChatDialog(ctx, a.ID, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 5; i++ {
		if _, err := q.SendChatMessage(ctx, a.ID, d.ID, fmt.Sprintf("m%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	page1, err := q.ChatMessages(ctx, b.ID, d.ID, 0, 2)
	if err != nil || len(page1.Messages) != 2 || !page1.HasMore || page1.Messages[0].Body != "m4" || page1.Messages[1].Body != "m5" {
		t.Fatalf("страница 1: %+v, %v", page1, err)
	}
	page2, err := q.ChatMessages(ctx, b.ID, d.ID, page1.Messages[0].ID, 2)
	if err != nil || len(page2.Messages) != 2 || !page2.HasMore || page2.Messages[0].Body != "m2" || page2.Messages[1].Body != "m3" {
		t.Fatalf("страница 2: %+v, %v", page2, err)
	}
	page3, err := q.ChatMessages(ctx, b.ID, d.ID, page2.Messages[0].ID, 2)
	if err != nil || len(page3.Messages) != 1 || page3.HasMore || page3.Messages[0].Body != "m1" {
		t.Fatalf("страница 3: %+v, %v", page3, err)
	}
}

func TestChatRestrictions(t *testing.T) {
	q, ctx := testQueries(t), context.Background()
	admin := newUser(t, q, 9001)
	if _, err := q.db.ExecContext(ctx, `UPDATE users SET role = 'admin' WHERE id = $1`, admin.ID); err != nil {
		t.Fatal(err)
	}
	newPair := func() (model.User, model.User, int64) {
		a, b := newUser(t, q, 9001), newUser(t, q, 9001)
		d, err := q.OpenChatDialog(ctx, a.ID, b.ID)
		if err != nil {
			t.Fatal(err)
		}
		return a, b, d.ID
	}

	t.Run("посторонний не пишет", func(t *testing.T) {
		_, _, d := newPair()
		c := newUser(t, q, 9001)
		if _, err := q.SendChatMessage(ctx, c.ID, d, "эй"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("забаненный не пишет", func(t *testing.T) {
		a, _, d := newPair()
		if err := q.BlockUser(ctx, admin.ID, a.ID, "спам"); err != nil {
			t.Fatal(err)
		}
		if _, err := q.SendChatMessage(ctx, a.ID, d, "привет"); apiCode(err) != "account_blocked" {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("замороженный не пишет и не начинает диалог, но читает", func(t *testing.T) {
		a, b, d := newPair()
		if _, err := q.SendChatMessage(ctx, b.ID, d, "до заморозки"); err != nil {
			t.Fatal(err)
		}
		if _, err := q.FreezeUser(ctx, admin.ID, a.ID, "жалобы", time.Time{}); err != nil {
			t.Fatal(err)
		}
		if _, err := q.SendChatMessage(ctx, a.ID, d, "привет"); apiCode(err) != "account_frozen" {
			t.Fatalf("got %v", err)
		}
		other := newUser(t, q, 9001)
		if _, err := q.OpenChatDialog(ctx, a.ID, other.ID); apiCode(err) != "account_frozen" {
			t.Fatalf("новый диалог: %v", err)
		}
		if h, err := q.ChatMessages(ctx, a.ID, d, 0, 0); err != nil || len(h.Messages) != 1 {
			t.Fatalf("замороженный должен читать: %+v, %v", h, err)
		}
		if _, err := q.SendChatMessage(ctx, b.ID, d, "ответ замороженному"); err != nil {
			t.Fatalf("замороженному писать можно: %v", err)
		}
		if _, err := q.UnfreezeUser(ctx, admin.ID, a.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := q.SendChatMessage(ctx, a.ID, d, "я снова с вами"); err != nil {
			t.Fatalf("после разморозки: %v", err)
		}
	})
	t.Run("блокировка собеседника", func(t *testing.T) {
		a, b, d := newPair()
		peer, err := q.SetChatBlocked(ctx, a.ID, d, true)
		if err != nil || peer != b.ID {
			t.Fatalf("SetChatBlocked: %d, %v", peer, err)
		}
		if _, err := q.SendChatMessage(ctx, b.ID, d, "эй"); apiCode(err) != "blocked_by_peer" {
			t.Fatalf("заблокированный пишет: %v", err)
		}
		if _, err := q.SendChatMessage(ctx, a.ID, d, "эй"); apiCode(err) != "you_blocked_peer" {
			t.Fatalf("блокирующий пишет: %v", err)
		}
		if dl, _ := q.ChatDialog(ctx, a.ID, d); !dl.BlockedByMe || dl.BlockedMe {
			t.Errorf("флаги у блокирующего: %+v", dl)
		}
		if dl, _ := q.ChatDialog(ctx, b.ID, d); dl.BlockedByMe || !dl.BlockedMe {
			t.Errorf("флаги у заблокированного: %+v", dl)
		}
		if _, err := q.SetChatBlocked(ctx, a.ID, d, false); err != nil {
			t.Fatal(err)
		}
		if _, err := q.SendChatMessage(ctx, b.ID, d, "мир?"); err != nil {
			t.Fatalf("после разблокировки: %v", err)
		}
		if _, err := q.SetChatBlocked(ctx, newUser(t, q, 9001).ID, d, true); !errors.Is(err, ErrNotFound) {
			t.Errorf("посторонний блокирует: %v", err)
		}
	})
	t.Run("адресат забанен", func(t *testing.T) {
		a, b, d := newPair()
		if err := q.BlockUser(ctx, admin.ID, b.ID, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := q.SendChatMessage(ctx, a.ID, d, "привет"); apiCode(err) != "recipient_unavailable" {
			t.Fatalf("got %v", err)
		}
		if _, err := q.OpenChatDialog(ctx, newUser(t, q, 9001).ID, b.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("новый диалог с забаненным: %v", err)
		}
	})
	t.Run("администратора заморозить нельзя", func(t *testing.T) {
		if _, err := q.FreezeUser(ctx, admin.ID, admin.ID, "", time.Time{}); apiCode(err) != "forbidden_target" {
			t.Fatalf("got %v", err)
		}
	})
}

func TestChatDialogsAndSearchAreAvailableAcrossDorms(t *testing.T) {
	q, ctx := testQueries(t), context.Background()
	a := newUser(t, q, 9001)
	same := newUser(t, q, 9001)
	other := newUser(t, q, 9002)
	banned := newUser(t, q, 9001)
	admin := newUser(t, q, 9001)
	if _, err := q.db.ExecContext(ctx, `UPDATE users SET role = 'admin' WHERE id = $1`, admin.ID); err != nil {
		t.Fatal(err)
	}
	if err := q.BlockUser(ctx, admin.ID, banned.ID, ""); err != nil {
		t.Fatal(err)
	}

	seen := map[int64]bool{}
	for _, name := range []string{a.Username, other.Username, banned.Username} {
		users, err := q.SearchChatUsers(ctx, a.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		for _, u := range users {
			seen[u.ID] = true
		}
	}
	if seen[a.ID] || !seen[other.ID] || seen[banned.ID] {
		t.Errorf("ожидались пользователи из других общежитий, кроме себя и заблокированных: self=%v other=%v banned=%v", seen[a.ID], seen[other.ID], seen[banned.ID])
	}
	found, err := q.SearchChatUsers(ctx, a.ID, same.Username)
	if err != nil || len(found) != 1 || found[0].ID != same.ID || found[0].DialogID != nil {
		t.Fatalf("поиск по никнейму: %+v, %v", found, err)
	}
	if found, _ := q.SearchChatUsers(ctx, a.ID, "%"); len(found) != 0 {
		t.Errorf("«%%» должен искаться буквально, got %d", len(found))
	}

	if _, err := q.OpenChatDialog(ctx, a.ID, other.ID); err != nil {
		t.Fatalf("диалог с пользователем другого общежития: %v", err)
	}
	if _, err := q.OpenChatDialog(ctx, a.ID, a.ID); apiCode(err) != "validation" {
		t.Fatalf("диалог с самим собой: %v", err)
	}
	if _, err := q.OpenChatDialog(ctx, a.ID, 1<<40); !errors.Is(err, ErrNotFound) {
		t.Fatalf("несуществующий пользователь: %v", err)
	}
	d, err := q.OpenChatDialog(ctx, a.ID, same.ID)
	if err != nil {
		t.Fatal(err)
	}
	if found, _ = q.SearchChatUsers(ctx, a.ID, same.Username); len(found) != 1 || found[0].DialogID == nil || *found[0].DialogID != d.ID {
		t.Errorf("в поиске должен быть id существующего диалога: %+v", found)
	}
	// пользователь без общежития также видит пользователей других общежитий
	if _, err := q.db.ExecContext(ctx, `UPDATE users SET dorm_id = NULL WHERE id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}
	if found, _ = q.SearchChatUsers(ctx, a.ID, ""); len(found) == 0 {
		t.Errorf("без общежития поиск должен включать других пользователей")
	}
}

/* ---------- диалог по итогам аукциона ---------- */

func newFinishedLot(t *testing.T, q *Queries, author int64, ends string, bids map[int64]int) int64 {
	t.Helper()
	ctx := context.Background()
	if _, err := q.db.ExecContext(ctx, `INSERT INTO categories (id, name, description) VALUES ('t-cat', 'Тест', '') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	if _, err := q.db.ExecContext(ctx, `INSERT INTO subcategories (id, category_id, name) VALUES ('t-sub', 't-cat', 'Тест') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	var id int64
	err := q.db.QueryRowContext(ctx, `
		INSERT INTO lots (title, description, image, category_id, subcategory_id, author_id, start_price, step,
		                  created_at, ends_at, anti_snipe_window_sec, anti_snipe_extend_sec)
		VALUES ('Велосипед', 'описание', '/x.jpg', 't-cat', 't-sub', $1, 100, 10,
		        now() - interval '2 days', now() + $2::interval, 0, 0) RETURNING id`,
		author, ends).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	for uid, amount := range bids {
		if _, err := q.db.ExecContext(ctx, `INSERT INTO bids (lot_id, user_id, amount) VALUES ($1, $2, $3)`, id, uid, amount); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func TestAuctionFinishCreatesDialog(t *testing.T) {
	q, ctx := testQueries(t), context.Background()
	seller, winner, loser := newUser(t, q, 9001), newUser(t, q, 9002), newUser(t, q, 9002)

	// пользователи из разных общежитий могут написать друг другу до аукциона
	if _, err := q.OpenChatDialog(ctx, seller.ID, winner.ID); err != nil {
		t.Fatalf("до аукциона: %v", err)
	}

	lot := newFinishedLot(t, q, seller.ID, "-1 second", map[int64]int{winner.ID: 1500, loser.ID: 1200})
	out, err := q.MarkFinished(ctx, lot)
	chat := firstChat(out)
	if err != nil || chat == nil {
		t.Fatalf("MarkFinished: %+v, %v", out, err)
	}
	m := chat.Message
	if m.Kind != model.ChatKindSystem || m.SenderID != nil || m.LotID == nil || *m.LotID != lot {
		t.Errorf("системное сообщение: %+v", m)
	}
	for _, want := range []string{"Велосипед", winner.Username, "1\u00a0500\u00a0₽"} {
		if !strings.Contains(m.Body, want) {
			t.Errorf("в тексте %q нет %q", m.Body, want)
		}
	}
	if chat.Users != [2]int64{min(seller.ID, winner.ID), max(seller.ID, winner.ID)} {
		t.Errorf("участники: %v", chat.Users)
	}

	// диалог есть у обоих, сообщение непрочитано, проигравший ничего не получил
	for _, u := range []model.User{seller, winner} {
		list, err := q.ChatDialogs(ctx, u.ID)
		if err != nil || len(list) != 1 || list[0].Unread != 1 || list[0].LastMessage == nil || list[0].LastMessage.ID != m.ID {
			t.Fatalf("диалоги %d: %+v, %v", u.ID, list, err)
		}
	}
	if list, _ := q.ChatDialogs(ctx, loser.ID); len(list) != 0 {
		t.Errorf("у проигравшего диалогов быть не должно")
	}

	// повторное завершение ничего не дублирует
	if again, err := q.MarkFinished(ctx, lot); err != nil || !again.Empty() {
		t.Fatalf("повторный MarkFinished: %v, %v", again, err)
	}
	if h, _ := q.ChatMessages(ctx, seller.ID, chat.Message.DialogID, 0, 0); len(h.Messages) != 1 {
		t.Errorf("сообщений должно быть 1, got %d", len(h.Messages))
	}

	// теперь им можно писать друг другу, хоть общежития разные; контакт лота ведёт в диалог
	if _, err := q.SendChatMessage(ctx, seller.ID, chat.Message.DialogID, "Когда заберёте?"); err != nil {
		t.Fatalf("продавец пишет победителю: %v", err)
	}
	l, err := q.GetLot(ctx, seller.ID, lot)
	if err != nil || l.Contact == nil || l.Contact.UserID != winner.ID || l.Contact.DialogID == nil || *l.Contact.DialogID != chat.Message.DialogID {
		t.Fatalf("contact продавца: %+v, %v", l.Contact, err)
	}
	if l, err = q.GetLot(ctx, winner.ID, lot); err != nil || l.Contact == nil || l.Contact.UserID != seller.ID || l.Contact.Role != "Продавец" {
		t.Fatalf("contact победителя: %+v, %v", l.Contact, err)
	}

	// второй аукцион той же пары: тот же диалог, второе системное сообщение
	lot2 := newFinishedLot(t, q, seller.ID, "-1 second", map[int64]int{winner.ID: 700})
	out2, err := q.MarkFinished(ctx, lot2)
	chat2 := firstChat(out2)
	if err != nil || chat2 == nil || chat2.Message.DialogID != chat.Message.DialogID {
		t.Fatalf("второй аукцион: %+v, %v", chat2, err)
	}
}

func TestAuctionWithoutBidsCreatesNoDialog(t *testing.T) {
	q, ctx := testQueries(t), context.Background()
	seller := newUser(t, q, 9001)
	lot := newFinishedLot(t, q, seller.ID, "-1 second", nil)
	out, err := q.MarkFinished(ctx, lot)
	if err != nil || len(out.Chats) != 0 {
		t.Fatalf("без ставок диалога быть не должно: %+v, %v", out, err)
	}
	// продавцу — уведомление «лот завершён без ставок»
	if len(out.Notes) != 1 || out.Notes[0].Type != model.NoteLotUnsold || out.Notes[0].UserID != seller.ID {
		t.Errorf("уведомления: %+v", out.Notes)
	}
	if list, _ := q.ChatDialogs(ctx, seller.ID); len(list) != 0 {
		t.Errorf("диалогов быть не должно")
	}
}

func TestAuctionChatIgnoresBlocks(t *testing.T) {
	q, ctx := testQueries(t), context.Background()
	seller, winner := newUser(t, q, 9001), newUser(t, q, 9001)
	d, err := q.OpenChatDialog(ctx, seller.ID, winner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.SetChatBlocked(ctx, winner.ID, d.ID, true); err != nil { // победитель заблокировал продавца
		t.Fatal(err)
	}
	lot := newFinishedLot(t, q, seller.ID, "-1 second", map[int64]int{winner.ID: 500})
	out, err := q.MarkFinished(ctx, lot)
	chat := firstChat(out)
	if err != nil || chat == nil || chat.Message.DialogID != d.ID {
		t.Fatalf("системное сообщение должно дойти и при блокировке: %+v, %v", chat, err)
	}
}

func TestFinalizeExpiredReturnsChats(t *testing.T) {
	q, ctx := testQueries(t), context.Background()
	seller, winner := newUser(t, q, 9001), newUser(t, q, 9001)
	lot := newFinishedLot(t, q, seller.ID, "-1 second", map[int64]int{winner.ID: 500})
	ids, out, err := q.FinalizeExpired(ctx)
	chats := out.Chats
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, id := range ids {
		found = found || id == lot
	}
	var mine *ChatSent
	for i := range chats {
		if chats[i].Message.LotID != nil && *chats[i].Message.LotID == lot {
			mine = &chats[i]
		}
	}
	if !found || mine == nil {
		t.Fatalf("FinalizeExpired не вернул лот %d / его сообщение: ids=%v", lot, ids)
	}
}

func TestForceFinishCreatesDialog(t *testing.T) {
	q, ctx := testQueries(t), context.Background()
	admin, seller, winner := newUser(t, q, 9001), newUser(t, q, 9001), newUser(t, q, 9001)
	if _, err := q.db.ExecContext(ctx, `UPDATE users SET role = 'admin' WHERE id = $1`, admin.ID); err != nil {
		t.Fatal(err)
	}
	lot := newFinishedLot(t, q, seller.ID, "1 hour", map[int64]int{winner.ID: 900})
	res, err := q.ForceFinish(ctx, admin.ID, lot, "досрочно")
	chat := firstChat(res.Out)
	if err != nil || res.WinnerID != winner.ID || chat == nil {
		t.Fatalf("ForceFinish: %+v, %v", res, err)
	}
	if chat.Message.LotID == nil || *chat.Message.LotID != lot || chat.Message.Kind != model.ChatKindSystem {
		t.Errorf("сообщение: %+v", chat.Message)
	}
	if n, _ := q.ChatUnread(ctx, winner.ID); n != 1 {
		t.Errorf("у победителя 1 непрочитанное, got %d", n)
	}

	// аукцион без ставок: диалога нет
	empty := newFinishedLot(t, q, seller.ID, "1 hour", nil)
	if res, err = q.ForceFinish(ctx, admin.ID, empty, ""); err != nil || len(res.Out.Chats) != 0 || res.WinnerID != 0 {
		t.Fatalf("ForceFinish без ставок: %+v, %v", res, err)
	}
}

// firstChat — системное сообщение из итогов операции (nil — его нет).
func firstChat(out Outcome) *ChatSent {
	if len(out.Chats) == 0 {
		return nil
	}
	return &out.Chats[0]
}
