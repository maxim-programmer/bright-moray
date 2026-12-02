package db

import (
	"auction/model"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// Жалобы на диалоги и чтение переписки администратором.
//
// Принципы:
//   - Жалоба прикрепляет копии последних сообщений диалога (доказательства): их не изменить задним числом.
//   - Администратор читает переписку только через жалобу: прикреплённые сообщения (всегда) или весь диалог до
//     момента подачи жалобы (пока жалоба не рассмотрена). Других путей к чужим диалогам нет.
//   - Каждое чтение записывается в журнал событий в той же транзакции, что и выборка сообщений: нет записи в
//     журнале — нет и данных. Просмотр списка жалоб (без текста переписки) не журналируется.

const chatReportSelect = `
SELECT r.id, r.dialog_id, r.status, r.reason, r.created_at, r.resolved_at, r.resolved_by, COALESCE(r.resolution, ''),
       a.id, a.username, a.name, b.id, b.username, b.name,
       (SELECT COUNT(*) FROM chat_report_messages m WHERE m.report_id = r.id)
FROM chat_reports r
JOIN users a ON a.id = r.reporter_id
JOIN users b ON b.id = r.reported_id
`

func scanChatReport(row interface{ Scan(...any) error }) (model.ChatReport, error) {
	var r model.ChatReport
	var created time.Time
	var resolvedAt sql.NullTime
	var resolvedBy sql.NullInt64
	err := row.Scan(&r.ID, &r.DialogID, &r.Status, &r.Reason, &created, &resolvedAt, &resolvedBy, &r.Resolution,
		&r.Reporter.ID, &r.Reporter.Username, &r.Reporter.Name,
		&r.Reported.ID, &r.Reported.Username, &r.Reported.Name, &r.Attached)
	if err != nil {
		return r, err
	}
	r.CreatedAt = ms(created)
	if resolvedAt.Valid {
		v := ms(resolvedAt.Time)
		r.ResolvedAt = &v
	}
	if resolvedBy.Valid {
		v := resolvedBy.Int64
		r.ResolvedBy = &v
	}
	return r, nil
}

func chatReportByID(ctx context.Context, ex chatDB, id int64) (model.ChatReport, error) {
	r, err := scanChatReport(ex.QueryRowContext(ctx, chatReportSelect+`WHERE r.id = $1`, id))
	return r, mapErr(err)
}

// CreateChatReport подаёт жалобу участника диалога на собеседника: сохраняет текст жалобы и копии
// последних model.ChatReportMessages сообщений диалога. ErrNotFound — диалога нет или жалующийся не участвует.
// Одна нерассмотренная жалоба от человека на диалог (409 already_reported); в пустом диалоге жаловаться не на что.
func (q *Queries) CreateChatReport(ctx context.Context, reporterID, dialogID int64, reason string) (model.ChatReport, error) {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return model.ChatReport{}, err
	}
	defer tx.Rollback()

	var reportedID int64
	err = tx.QueryRowContext(ctx, `
		SELECT o.user_id FROM chat_participants p
		JOIN chat_participants o ON o.dialog_id = p.dialog_id AND o.user_id <> p.user_id
		WHERE p.dialog_id = $1 AND p.user_id = $2`, dialogID, reporterID).Scan(&reportedID)
	if err != nil {
		return model.ChatReport{}, mapErr(err)
	}
	var upTo int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(id), 0) FROM chat_messages WHERE dialog_id = $1`, dialogID).Scan(&upTo); err != nil {
		return model.ChatReport{}, err
	}
	if upTo == 0 {
		return model.ChatReport{}, model.Errf(409, "empty_dialog", "В диалоге нет сообщений, жаловаться не на что")
	}

	var id int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO chat_reports (dialog_id, reporter_id, reported_id, reason, up_to_message_id)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`, dialogID, reporterID, reportedID, reason, upTo).Scan(&id)
	if err != nil {
		if err = mapErr(err); errors.Is(err, ErrConflict) {
			return model.ChatReport{}, model.Errf(409, "already_reported", "Вы уже пожаловались на этот диалог, жалоба на рассмотрении")
		}
		return model.ChatReport{}, err
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO chat_report_messages (report_id, message_id, sender_id, kind, body, lot_id, created_at)
		SELECT $1, id, sender_id, kind, body, lot_id, created_at FROM chat_messages
		WHERE dialog_id = $2 AND id <= $3 ORDER BY id DESC LIMIT $4`, id, dialogID, upTo, model.ChatReportMessages)
	if err != nil {
		return model.ChatReport{}, mapErr(err)
	}
	attached, _ := res.RowsAffected()
	if err := insertEvent(ctx, tx, EventInput{
		Type: model.EvChatReportCreated, UserID: reportedID, ActorID: reporterID,
		Details: map[string]any{"reportId": id, "dialogId": dialogID, "attached": attached},
	}); err != nil {
		return model.ChatReport{}, err
	}
	report, err := chatReportByID(ctx, tx, id)
	if err != nil {
		return report, err
	}
	return report, tx.Commit()
}

// ListChatReports — жалобы (без текста переписки): нерассмотренные сверху, затем по убыванию даты.
func (q *Queries) ListChatReports(ctx context.Context, f model.ChatReportFilter, limit, offset int) ([]model.ChatReport, int, error) {
	where, args := "WHERE true", []any{}
	if f.Status != "" {
		args = append(args, f.Status)
		where += " AND r.status = $" + strconv.Itoa(len(args))
	}
	if f.ReportedID > 0 {
		args = append(args, f.ReportedID)
		where += " AND r.reported_id = $" + strconv.Itoa(len(args))
	}
	var total int
	if err := q.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM chat_reports r `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := q.db.QueryContext(ctx, chatReportSelect+where+
		fmt.Sprintf(` ORDER BY (r.status = 'open') DESC, r.created_at DESC, r.id DESC LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []model.ChatReport{}
	for rows.Next() {
		r, err := scanChatReport(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

// GetChatReport — сведения о жалобе без текста переписки.
func (q *Queries) GetChatReport(ctx context.Context, id int64) (model.ChatReport, error) {
	return chatReportByID(ctx, q.db, id)
}

// auditChatRead записывает в журнал факт чтения переписки администратором.
func auditChatRead(ctx context.Context, ex chatDB, adminID int64, r model.ChatReport, scope string, count int, before int64) error {
	d := map[string]any{
		"reportId": r.ID, "dialogId": r.DialogID, "scope": scope, "messages": count,
		"reporterId": r.Reporter.ID, "reportedId": r.Reported.ID,
	}
	if before > 0 {
		d["before"] = before
	}
	return insertEvent(ctx, ex, EventInput{
		Type: model.EvChatAdminRead, UserID: r.Reported.ID, ActorID: adminID, ByAdmin: true, Details: d,
	})
}

// AdminChatEvidence — сообщения, прикреплённые к жалобе (копии на момент подачи), от старых к новым.
// Доступно для любой жалобы; чтение записывается в журнал.
func (q *Queries) AdminChatEvidence(ctx context.Context, adminID, reportID int64) (model.ChatReportView, error) {
	var v model.ChatReportView
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return v, err
	}
	defer tx.Rollback()

	if v.Report, err = chatReportByID(ctx, tx, reportID); err != nil {
		return v, err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT message_id, sender_id, kind, body, lot_id, created_at FROM chat_report_messages
		WHERE report_id = $1 ORDER BY message_id`, reportID)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	v.Messages = []model.ChatMessage{}
	for rows.Next() {
		m := model.ChatMessage{DialogID: v.Report.DialogID}
		var sender, lot sql.NullInt64
		var created time.Time
		if err := rows.Scan(&m.ID, &sender, &m.Kind, &m.Body, &lot, &created); err != nil {
			return v, err
		}
		if sender.Valid {
			s := sender.Int64
			m.SenderID = &s
		}
		if lot.Valid {
			l := lot.Int64
			m.LotID = &l
		}
		m.CreatedAt = ms(created)
		v.Messages = append(v.Messages, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return v, err
	}
	if err := auditChatRead(ctx, tx, adminID, v.Report, "evidence", len(v.Messages), 0); err != nil {
		return v, err
	}
	if err := tx.Commit(); err != nil {
		return model.ChatReportView{}, err
	}
	return v, nil
}

// AdminChatDialog — страница переписки по нерассмотренной жалобе: сообщения диалога до момента подачи
// жалобы (позже написанное недоступно) с id меньше before (0 — самые поздние), от старых к новым.
// Закрытая жалоба — 409 report_closed (остаются прикреплённые сообщения). Каждая страница пишется в журнал.
func (q *Queries) AdminChatDialog(ctx context.Context, adminID, reportID, before int64, limit int) (model.ChatReportView, error) {
	var v model.ChatReportView
	if limit <= 0 {
		limit = model.ChatHistoryLimit
	}
	if limit > model.ChatHistoryMax {
		limit = model.ChatHistoryMax
	}
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return v, err
	}
	defer tx.Rollback()

	if v.Report, err = chatReportByID(ctx, tx, reportID); err != nil {
		return v, err
	}
	if v.Report.Status != model.ReportOpen {
		return model.ChatReportView{}, model.Errf(409, "report_closed",
			"Жалоба рассмотрена: вся переписка недоступна, остаются прикреплённые к жалобе сообщения")
	}
	var upTo int64
	if err := tx.QueryRowContext(ctx, `SELECT up_to_message_id FROM chat_reports WHERE id = $1`, reportID).Scan(&upTo); err != nil {
		return v, mapErr(err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+chatMessageCols+` FROM chat_messages m
		WHERE m.dialog_id = $1 AND m.id <= $2 AND ($3::bigint = 0 OR m.id < $3::bigint)
		ORDER BY m.id DESC LIMIT $4`, v.Report.DialogID, upTo, before, limit+1)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	v.Messages = []model.ChatMessage{}
	for rows.Next() {
		m, err := scanChatMessage(rows)
		if err != nil {
			return v, err
		}
		v.Messages = append(v.Messages, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return v, err
	}
	if len(v.Messages) > limit {
		v.HasMore = true
		v.Messages = v.Messages[:limit]
	}
	for i, j := 0, len(v.Messages)-1; i < j; i, j = i+1, j-1 {
		v.Messages[i], v.Messages[j] = v.Messages[j], v.Messages[i]
	}
	if err := auditChatRead(ctx, tx, adminID, v.Report, "dialog", len(v.Messages), before); err != nil {
		return v, err
	}
	if err := tx.Commit(); err != nil {
		return model.ChatReportView{}, err
	}
	return v, nil
}

// ResolveChatReport закрывает жалобу: status — model.ReportResolved (нарушение подтверждено) или
// model.ReportDismissed (отклонена). Меры к пользователю (заморозка, бан) администратор применяет отдельно.
func (q *Queries) ResolveChatReport(ctx context.Context, adminID, reportID int64, status, resolution string) (model.ChatReport, error) {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return model.ChatReport{}, err
	}
	defer tx.Rollback()

	var reportedID, dialogID int64
	err = tx.QueryRowContext(ctx, `
		UPDATE chat_reports SET status = $2, resolved_at = clock_timestamp(), resolved_by = $3, resolution = $4
		WHERE id = $1 AND status = 'open' RETURNING reported_id, dialog_id`,
		reportID, status, adminID, reasonArg(resolution)).Scan(&reportedID, &dialogID)
	if errors.Is(err, sql.ErrNoRows) {
		var exists bool
		if e := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM chat_reports WHERE id = $1)`, reportID).Scan(&exists); e != nil {
			return model.ChatReport{}, e
		}
		if !exists {
			return model.ChatReport{}, ErrNotFound
		}
		return model.ChatReport{}, model.Errf(409, "already_resolved", "Жалоба уже рассмотрена")
	}
	if err != nil {
		return model.ChatReport{}, mapErr(err)
	}
	if err := insertEvent(ctx, tx, EventInput{
		Type: model.EvChatReportResolved, UserID: reportedID, ActorID: adminID, ByAdmin: true,
		Details: map[string]any{"reportId": reportID, "dialogId": dialogID, "status": status, "resolution": resolution},
	}); err != nil {
		return model.ChatReport{}, err
	}
	report, err := chatReportByID(ctx, tx, reportID)
	if err != nil {
		return report, err
	}
	return report, tx.Commit()
}
