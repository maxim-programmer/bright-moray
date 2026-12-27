package db

import (
	"auction/model"
	"context"
	"fmt"
	"slices"
	"testing"
)

func adminUser(t *testing.T, q *Queries) model.User {
	t.Helper()
	u := newUser(t, q, 9001)
	if _, err := q.db.ExecContext(context.Background(), `UPDATE users SET role = 'admin' WHERE id = $1`, u.ID); err != nil {
		t.Fatal(err)
	}
	return u
}

// auditCount — сколько раз администратор читал переписку по жалобе (записи chat.admin_read в журнале).
func auditCount(t *testing.T, q *Queries, complaintID int64, scope string) int {
	t.Helper()
	var n int
	err := q.db.QueryRowContext(context.Background(), `
		SELECT COUNT(*) FROM events WHERE type = $1 AND by_admin AND details->>'scope' = $2 AND (details->>'complaintId')::bigint = $3`,
		model.EvChatAdminRead, scope, complaintID).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// chatComplaintOn — жалоба на общение с пользователем target.
func chatComplaintOn(target int64, text string) NewComplaint {
	return NewComplaint{Category: model.CategoryChat, TargetID: target, Type: model.ComplaintInsult, Description: text}
}

func TestChatComplaintEvidenceAndAdminAccess(t *testing.T) {
	q, ctx, s := testQueries(t), context.Background(), model.DefaultSettings()
	admin := adminUser(t, q)
	a, b, stranger := newUser(t, q, 9001), newUser(t, q, 9001), newUser(t, q, 9001)
	d, err := q.OpenChatDialog(ctx, a.ID, b.ID)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := q.CreateComplaint(ctx, a.ID, chatComplaintOn(b.ID, "спам")); apiCode(err) != "empty_dialog" {
		t.Fatalf("жалоба на пустой диалог: %v", err)
	}
	total := model.ComplaintChatMessages + 5
	for i := 1; i <= total; i++ {
		sender := a.ID
		if i%2 == 0 {
			sender = b.ID
		}
		if _, err := q.SendChatMessage(ctx, sender, d.ID, fmt.Sprintf("msg %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := q.CreateComplaint(ctx, stranger.ID, chatComplaintOn(b.ID, "не переписывались")); apiCode(err) != "empty_dialog" {
		t.Fatalf("жалоба без переписки: %v", err)
	}

	c, err := q.CreateComplaint(ctx, a.ID, chatComplaintOn(b.ID, "оскорбления"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != model.ComplaintOpen || c.LotID != nil || c.Author.ID != a.ID || c.Target.ID != b.ID || len(c.Messages) != model.ComplaintChatMessages {
		t.Fatalf("жалоба: %+v", c)
	}
	if _, err := q.CreateComplaint(ctx, a.ID, chatComplaintOn(b.ID, "ещё раз")); apiCode(err) != "already_open" {
		t.Fatalf("повторная жалоба: %v", err)
	}
	if _, err := q.CreateComplaint(ctx, b.ID, chatComplaintOn(a.ID, "и он тоже")); err != nil {
		t.Fatalf("встречная жалоба должна приниматься: %v", err)
	}
	// позже написанное в жалобу и в доступ админа не попадает
	if _, err := q.SendChatMessage(ctx, b.ID, d.ID, "написано после жалобы"); err != nil {
		t.Fatal(err)
	}

	// карточка для администратора — без текста переписки и без записи в журнал
	card, err := q.GetComplaint(ctx, admin.ID, c.ID, true)
	if err != nil || card.Messages != nil || card.MessagesCount != model.ComplaintChatMessages || card.DialogID == nil {
		t.Fatalf("карточка администратора: %+v, %v", card, err)
	}
	// тот, на кого пожаловались, не узнаёт, кто это сделал
	seen, err := q.GetComplaint(ctx, b.ID, c.ID, false)
	if err != nil || seen.Author.ID != 0 || seen.Author.Username != "" || seen.Description != "" || seen.DialogID != nil || seen.Mine {
		t.Fatalf("глазами нарушителя: %+v, %v", seen, err)
	}

	// --- доказательства: последние N сообщений, от старых к новым, копией
	last := fmt.Sprintf("msg %d", total)
	ev, err := q.AdminComplaintEvidence(ctx, admin.ID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ev.Messages) != model.ComplaintChatMessages || ev.Messages[0].Body != "msg 6" || ev.Messages[len(ev.Messages)-1].Body != last {
		t.Fatalf("доказательства: %+v", ev.Messages)
	}

	// --- вся переписка до момента жалобы
	page1, err := q.AdminComplaintDialog(ctx, admin.ID, c.ID, 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(page1.Messages) != 20 || !page1.HasMore || page1.Messages[19].Body != last {
		t.Fatalf("страница 1: %+v", page1)
	}
	page2, err := q.AdminComplaintDialog(ctx, admin.ID, c.ID, page1.Messages[0].ID, 20)
	if err != nil || len(page2.Messages) != total-20 || page2.HasMore || page2.Messages[0].Body != "msg 1" {
		t.Fatalf("страница 2: %+v, %v", page2, err)
	}
	if e, p := auditCount(t, q, c.ID, "evidence"), auditCount(t, q, c.ID, "dialog"); e != 1 || p != 2 {
		t.Errorf("журнал: доказательства %d, страницы диалога %d", e, p)
	}
	var logged int
	if err := q.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM events WHERE type = $1 AND actor_id = $2 AND user_id = $3 AND (details->>'complaintId')::bigint = $4
		  AND (details->>'dialogId')::bigint = $5 AND (details->>'authorId')::bigint = $6`,
		model.EvChatAdminRead, admin.ID, b.ID, c.ID, d.ID, a.ID).Scan(&logged); err != nil || logged != 3 {
		t.Errorf("в журнале должны быть администратор, пользователь, жалоба и диалог: %d, %v", logged, err)
	}
	// чтение админом не меняет «прочитано» у участников
	if dl, _ := q.ChatDialog(ctx, a.ID, d.ID); dl.Unread != 1 {
		t.Errorf("непрочитанные у a: %d, ожидалось 1", dl.Unread)
	}

	// --- рассмотрение: полная переписка закрывается, доказательства остаются
	res, err := q.ResolveComplaint(ctx, admin.ID, c.ID, ComplaintDecision{Accept: true, Comment: "подтверждено"}, s)
	if err != nil {
		t.Fatal(err)
	}
	if res.Complaint.Messages != nil {
		t.Errorf("ответ на решение не должен содержать переписку в обход журнала")
	}
	if _, err := q.AdminComplaintDialog(ctx, admin.ID, c.ID, 0, 20); apiCode(err) != "complaint_closed" {
		t.Fatalf("чтение диалога по закрытой жалобе: %v", err)
	}
	if auditCount(t, q, c.ID, "dialog") != 2 {
		t.Errorf("отказ не должен записываться как чтение")
	}
	if ev, err = q.AdminComplaintEvidence(ctx, admin.ID, c.ID); err != nil || len(ev.Messages) != model.ComplaintChatMessages {
		t.Fatalf("доказательства после рассмотрения: %v", err)
	}
	if stats, _ := q.GetUserStats(ctx, b.ID); stats.Complaints != 1 {
		t.Errorf("подтверждённых жалоб: %d", stats.Complaints)
	}
	// после рассмотрения можно пожаловаться снова
	if _, err := q.CreateComplaint(ctx, a.ID, chatComplaintOn(b.ID, "опять")); err != nil {
		t.Fatalf("новая жалоба после рассмотрения: %v", err)
	}
}

func TestChatComplaintEvidenceIsSnapshot(t *testing.T) {
	q, ctx := testQueries(t), context.Background()
	admin := adminUser(t, q)
	a, b := newUser(t, q, 9001), newUser(t, q, 9001)
	d, _ := q.OpenChatDialog(ctx, a.ID, b.ID)
	m, err := q.SendChatMessage(ctx, b.ID, d.ID, "оригинал")
	if err != nil {
		t.Fatal(err)
	}
	c, err := q.CreateComplaint(ctx, a.ID, chatComplaintOn(b.ID, "жалоба"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.db.ExecContext(ctx, `UPDATE chat_messages SET body = 'подделка' WHERE id = $1`, m.Message.ID); err != nil {
		t.Fatal(err)
	}
	ev, err := q.AdminComplaintEvidence(ctx, admin.ID, c.ID)
	if err != nil || len(ev.Messages) != 1 || ev.Messages[0].Body != "оригинал" || ev.Messages[0].ID != m.Message.ID {
		t.Fatalf("доказательство должно быть копией: %+v, %v", ev.Messages, err)
	}
}

func TestProfileComplaint(t *testing.T) {
	q, ctx := testQueries(t), context.Background()
	admin := adminUser(t, q)
	a, b := newUser(t, q, 9001), newUser(t, q, 9001)
	n := NewComplaint{Category: model.CategoryProfile, TargetID: b.ID, Type: model.ComplaintBadUsername, Description: "Оскорбительный никнейм"}

	bad := n
	bad.Type = model.ComplaintNoContact
	if _, err := q.CreateComplaint(ctx, a.ID, bad); apiCode(err) != "validation" {
		t.Fatalf("причина из другой категории: %v", err)
	}
	if _, err := q.CreateComplaint(ctx, b.ID, n); apiCode(err) != "validation" {
		t.Fatalf("жалоба на себя: %v", err)
	}
	c, err := q.CreateComplaint(ctx, a.ID, n)
	if err != nil || c.Title != "Профиль: неприемлемый никнейм" {
		t.Fatalf("жалоба: %+v, %v", c, err)
	}
	if _, err := q.CreateComplaint(ctx, a.ID, n); apiCode(err) != "already_open" {
		t.Fatalf("вторая открытая жалоба: %v", err)
	}
	// переписки у такой жалобы нет — и пути к чужим диалогам через неё тоже
	if _, err := q.AdminComplaintDialog(ctx, admin.ID, c.ID, 0, 20); apiCode(err) != "validation" {
		t.Fatalf("чтение переписки по жалобе на профиль: %v", err)
	}
	// никнейм сменили до рассмотрения — администратор видит, каким он был
	if _, err := q.db.ExecContext(ctx, `UPDATE users SET username = username || '_x' WHERE id = $1`, b.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := q.GetComplaint(ctx, admin.ID, c.ID, true); err != nil || got.TargetWas != b.Username || got.Target.Username != b.Username+"_x" {
		t.Fatalf("никнейм на момент жалобы: %+v, %v", got, err)
	}
	o, err := q.ComplaintOptions(ctx, a.ID, b.ID)
	if err != nil || o.HasChat || len(o.Lots) != 0 || !slices.Equal(o.Open, []string{model.CategoryProfile}) {
		t.Fatalf("доступные варианты: %+v, %v", o, err)
	}
}

func TestComplaintOptionsLots(t *testing.T) {
	q, ctx := testQueries(t), context.Background()
	seller, winner, loser := newUser(t, q, 9001), newUser(t, q, 9001), newUser(t, q, 9001)
	newFinishedLot(t, q, seller.ID, "1 hour", map[int64]int{winner.ID: 500}) // торги идут — в списке нет
	lot := newFinishedLot(t, q, seller.ID, "-1 second", map[int64]int{winner.ID: 500, loser.ID: 400})
	if _, err := q.MarkFinished(ctx, lot); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name       string
		me, target int64
		types      []string
	}{
		{"победитель на продавца", winner.ID, seller.ID, []string{"no_contact", "prohibited_item", "other"}},
		{"продавец на победителя", seller.ID, winner.ID, []string{"no_contact", "suspicious_bids", "other"}},
		{"проигравший на продавца", loser.ID, seller.ID, []string{"prohibited_item", "other"}},
		{"проигравший на победителя", loser.ID, winner.ID, []string{"suspicious_bids", "other"}},
	} {
		o, err := q.ComplaintOptions(ctx, c.me, c.target)
		if err != nil || len(o.Lots) != 1 || o.Lots[0].ID != lot || !slices.Equal(o.Lots[0].Types, c.types) {
			t.Errorf("%s: %+v, %v", c.name, o, err)
		}
	}
	if _, err := q.CreateComplaint(ctx, loser.ID, NewComplaint{
		Category: model.CategoryAuction, LotID: lot, TargetID: winner.ID, Type: model.ComplaintSuspicious, Description: "Ставки странные",
	}); err != nil {
		t.Fatal(err)
	}
	if o, err := q.ComplaintOptions(ctx, loser.ID, seller.ID); err != nil || len(o.Lots) != 0 {
		t.Errorf("по лоту уже есть жалоба: %+v, %v", o, err)
	}
}

func TestCLIRevokeAdminKeepsChats(t *testing.T) {
	// администратор, у которого есть переписка, при make admin-delete не удаляется, а только понижается
	q, ctx := testQueries(t), context.Background()
	adm := adminUser(t, q)
	if _, err := q.db.ExecContext(ctx, `INSERT INTO events (type, user_id, by_admin, details) VALUES ($1, $2, true, '{}')`, model.EvAdminCLICreated, adm.ID); err != nil {
		t.Fatal(err)
	}
	other := newUser(t, q, 9001)
	if _, err := ensureDialog(ctx, q.db, adm.ID, other.ID); err != nil {
		t.Fatal(err)
	}
	res, err := q.CLIRevokeAdmin(ctx, adm.Username)
	if err != nil || res.Action != CLIDemoted {
		t.Fatalf("CLIRevokeAdmin: %+v, %v", res, err)
	}
}
