package db

import (
	"auction/model"
	"context"
	"errors"
	"fmt"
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
func auditCount(t *testing.T, q *Queries, reportID int64, scope string) int {
	t.Helper()
	var n int
	err := q.db.QueryRowContext(context.Background(), `
		SELECT COUNT(*) FROM events WHERE type = $1 AND by_admin AND details->>'scope' = $2 AND (details->>'reportId')::bigint = $3`,
		model.EvChatAdminRead, scope, reportID).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestChatReportEvidenceAndAdminAccess(t *testing.T) {
	q, ctx := testQueries(t), context.Background()
	admin := adminUser(t, q)
	a, b, stranger := newUser(t, q, 9001), newUser(t, q, 9001), newUser(t, q, 9001)
	d, err := q.OpenChatDialog(ctx, a.ID, b.ID)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := q.CreateChatReport(ctx, a.ID, d.ID, "спам"); apiCode(err) != "empty_dialog" {
		t.Fatalf("жалоба на пустой диалог: %v", err)
	}
	total := model.ChatReportMessages + 5
	for i := 1; i <= total; i++ {
		sender := a.ID
		if i%2 == 0 {
			sender = b.ID
		}
		if _, err := q.SendChatMessage(ctx, sender, d.ID, fmt.Sprintf("msg %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := q.CreateChatReport(ctx, stranger.ID, d.ID, "я не участник"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("посторонний жалуется: %v", err)
	}

	report, err := q.CreateChatReport(ctx, a.ID, d.ID, "оскорбления")
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != model.ReportOpen || report.Reporter.ID != a.ID || report.Reported.ID != b.ID || report.Attached != model.ChatReportMessages || report.Reason != "оскорбления" {
		t.Fatalf("жалоба: %+v", report)
	}
	if _, err := q.CreateChatReport(ctx, a.ID, d.ID, "ещё раз"); apiCode(err) != "already_reported" {
		t.Fatalf("повторная жалоба: %v", err)
	}
	if r2, err := q.CreateChatReport(ctx, b.ID, d.ID, "и он тоже"); err != nil || r2.Reported.ID != a.ID {
		t.Fatalf("встречная жалоба должна приниматься: %+v, %v", r2, err)
	}

	// позже написанное в жалобу и в доступ админа не попадает
	if _, err := q.SendChatMessage(ctx, b.ID, d.ID, "написано после жалобы"); err != nil {
		t.Fatal(err)
	}

	// --- доказательства: последние N сообщений, от старых к новым, копией
	ev, err := q.AdminChatEvidence(ctx, admin.ID, report.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ev.Messages) != model.ChatReportMessages || ev.Messages[0].Body != "msg 6" || ev.Messages[len(ev.Messages)-1].Body != fmt.Sprintf("msg %d", total) {
		t.Fatalf("доказательства: %d сообщений, первое %q, последнее %q", len(ev.Messages), ev.Messages[0].Body, ev.Messages[len(ev.Messages)-1].Body)
	}
	if auditCount(t, q, report.ID, "evidence") != 1 {
		t.Errorf("чтение доказательств должно попасть в журнал")
	}

	// --- вся переписка до момента жалобы
	page1, err := q.AdminChatDialog(ctx, admin.ID, report.ID, 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(page1.Messages) != 20 || !page1.HasMore || page1.Messages[19].Body != fmt.Sprintf("msg %d", total) {
		t.Fatalf("страница 1: %d сообщений, hasMore=%v, последнее %q", len(page1.Messages), page1.HasMore, page1.Messages[len(page1.Messages)-1].Body)
	}
	for _, m := range page1.Messages {
		if m.Body == "написано после жалобы" {
			t.Fatalf("админ видит сообщение, написанное после жалобы")
		}
	}
	page2, err := q.AdminChatDialog(ctx, admin.ID, report.ID, page1.Messages[0].ID, 20)
	if err != nil || len(page2.Messages) != 15 || page2.HasMore || page2.Messages[0].Body != "msg 1" {
		t.Fatalf("страница 2: %+v, %v", page2, err)
	}
	if auditCount(t, q, report.ID, "dialog") != 2 {
		t.Errorf("каждая страница должна попасть в журнал, got %d", auditCount(t, q, report.ID, "dialog"))
	}
	var logged int
	if err := q.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM events WHERE type = $1 AND actor_id = $2 AND user_id = $3 AND (details->>'reportId')::bigint = $4
		  AND (details->>'dialogId')::bigint = $5 AND (details->>'reporterId')::bigint = $6`,
		model.EvChatAdminRead, admin.ID, b.ID, report.ID, d.ID, a.ID).Scan(&logged); err != nil || logged != 3 {
		t.Errorf("в журнале должны быть администратор, пользователь, жалоба и диалог: %d, %v", logged, err)
	}

	// чтение админом не меняет «прочитано» у участников: у a непрочитано только сообщение, написанное после жалобы
	if dl, _ := q.ChatDialog(ctx, a.ID, d.ID); dl.Unread != 1 {
		t.Errorf("непрочитанные у a: %d, ожидалось 1", dl.Unread)
	}

	// --- список и фильтры
	list, n, err := q.ListChatReports(ctx, model.ChatReportFilter{Status: model.ReportOpen, ReportedID: b.ID}, 10, 0)
	if err != nil || n != 1 || len(list) != 1 || list[0].ID != report.ID {
		t.Fatalf("список жалоб на b: %+v, %d, %v", list, n, err)
	}

	// --- рассмотрение: полная переписка закрывается, доказательства остаются
	if _, err := q.ResolveChatReport(ctx, admin.ID, report.ID, model.ReportResolved, "подтверждено"); err != nil {
		t.Fatal(err)
	}
	if _, err := q.ResolveChatReport(ctx, admin.ID, report.ID, model.ReportDismissed, ""); apiCode(err) != "already_resolved" {
		t.Fatalf("повторное рассмотрение: %v", err)
	}
	if _, err := q.ResolveChatReport(ctx, admin.ID, 1<<40, model.ReportResolved, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("несуществующая жалоба: %v", err)
	}
	if _, err := q.AdminChatDialog(ctx, admin.ID, report.ID, 0, 20); apiCode(err) != "report_closed" {
		t.Fatalf("чтение диалога по закрытой жалобе: %v", err)
	}
	if auditCount(t, q, report.ID, "dialog") != 2 {
		t.Errorf("отказ не должен записываться как чтение")
	}
	if ev, err = q.AdminChatEvidence(ctx, admin.ID, report.ID); err != nil || len(ev.Messages) != model.ChatReportMessages || ev.Report.Status != model.ReportResolved || ev.Report.ResolvedBy == nil || *ev.Report.ResolvedBy != admin.ID {
		t.Fatalf("доказательства после рассмотрения: %+v, %v", ev.Report, err)
	}
	if auditCount(t, q, report.ID, "evidence") != 2 {
		t.Errorf("повторное чтение доказательств тоже пишется в журнал")
	}
	var resolvedEvents int
	_ = q.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM events WHERE type = $1 AND (details->>'reportId')::bigint = $2`, model.EvChatReportResolved, report.ID).Scan(&resolvedEvents)
	if resolvedEvents != 1 {
		t.Errorf("рассмотрение должно быть в журнале один раз, got %d", resolvedEvents)
	}
	// после рассмотрения можно пожаловаться снова
	if _, err := q.CreateChatReport(ctx, a.ID, d.ID, "опять"); err != nil {
		t.Fatalf("новая жалоба после рассмотрения: %v", err)
	}
}

func TestChatReportEvidenceIsSnapshot(t *testing.T) {
	q, ctx := testQueries(t), context.Background()
	admin := adminUser(t, q)
	a, b := newUser(t, q, 9001), newUser(t, q, 9001)
	d, _ := q.OpenChatDialog(ctx, a.ID, b.ID)
	m, err := q.SendChatMessage(ctx, b.ID, d.ID, "оригинал")
	if err != nil {
		t.Fatal(err)
	}
	report, err := q.CreateChatReport(ctx, a.ID, d.ID, "жалоба")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.db.ExecContext(ctx, `UPDATE chat_messages SET body = 'подделка' WHERE id = $1`, m.Message.ID); err != nil {
		t.Fatal(err)
	}
	ev, err := q.AdminChatEvidence(ctx, admin.ID, report.ID)
	if err != nil || len(ev.Messages) != 1 || ev.Messages[0].Body != "оригинал" || ev.Messages[0].ID != m.Message.ID {
		t.Fatalf("доказательство должно быть копией: %+v, %v", ev.Messages, err)
	}
}

func TestChatReportNormalizeAndCLIKeepsChats(t *testing.T) {
	if _, err := model.NormalizeChatReason("  "); err == nil {
		t.Error("пустая жалоба должна отклоняться")
	}
	if _, err := model.NormalizeChatReason(string(make([]rune, model.ChatReportReason+1))); err == nil {
		t.Error("слишком длинная жалоба должна отклоняться")
	}
	if got, err := model.NormalizeChatReason(" оскорбляет\x00 "); err != nil || got != "оскорбляет" {
		t.Errorf("NormalizeChatReason: %q, %v", got, err)
	}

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
