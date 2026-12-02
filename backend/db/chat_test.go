package db

import (
	"auction/model"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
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
	u, err := q.CreateUser(context.Background(), fmt.Sprintf("t%d_%d", time.Now().UnixNano(), n), "hash", fmt.Sprintf("Тест %d", n), dorm)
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
		if err := q.FreezeUser(ctx, admin.ID, a.ID, "жалобы"); err != nil {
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
		if err := q.UnfreezeUser(ctx, admin.ID, a.ID); err != nil {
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
		if err := q.FreezeUser(ctx, admin.ID, admin.ID, ""); apiCode(err) != "forbidden_target" {
			t.Fatalf("got %v", err)
		}
	})
}

func TestChatDialogsAndSearchAreDormScoped(t *testing.T) {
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

	users, err := q.SearchChatUsers(ctx, a.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int64]bool{}
	for _, u := range users {
		seen[u.ID] = true
	}
	if seen[a.ID] || seen[other.ID] || seen[banned.ID] {
		t.Errorf("в поиск попали лишние: self=%v other=%v banned=%v", seen[a.ID], seen[other.ID], seen[banned.ID])
	}
	found, err := q.SearchChatUsers(ctx, a.ID, same.Username)
	if err != nil || len(found) != 1 || found[0].ID != same.ID || found[0].DialogID != nil {
		t.Fatalf("поиск по никнейму: %+v, %v", found, err)
	}
	if found, _ := q.SearchChatUsers(ctx, a.ID, "%"); len(found) != 0 {
		t.Errorf("«%%» должен искаться буквально, got %d", len(found))
	}

	if _, err := q.OpenChatDialog(ctx, a.ID, other.ID); apiCode(err) != "other_dorm" {
		t.Fatalf("чужое общежитие: %v", err)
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
	// пользователь без общежития ничего не находит
	if _, err := q.db.ExecContext(ctx, `UPDATE users SET dorm_id = NULL WHERE id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}
	if found, _ = q.SearchChatUsers(ctx, a.ID, ""); len(found) != 0 {
		t.Errorf("без общежития поиск пуст, got %d", len(found))
	}
}
