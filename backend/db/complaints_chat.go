package db

import (
	"auction/model"
	"context"
)

// Чтение переписки администратором.
//
// Принципы:
//   - К жалобе на общение прикрепляются копии последних сообщений диалога: их не изменить задним числом.
//   - Администратор читает переписку только через такую жалобу: прикреплённые сообщения (всегда) или весь
//     диалог до момента подачи (пока жалоба не рассмотрена). Других путей к чужим диалогам нет.
//   - Каждое чтение записывается в журнал событий в той же транзакции, что и выборка сообщений: нет записи
//     в журнале — нет и данных. Список и карточка жалобы текста переписки не содержат и не журналируются.

// auditChatRead записывает в журнал факт чтения переписки администратором.
func auditChatRead(ctx context.Context, ex chatDB, adminID int64, c model.Complaint, scope string, count int, before int64) error {
	d := map[string]any{
		"complaintId": c.ID, "dialogId": c.DialogID, "scope": scope, "messages": count,
		"authorId": c.Author.ID, "targetId": c.Target.ID,
	}
	if before > 0 {
		d["before"] = before
	}
	return insertEvent(ctx, ex, EventInput{
		Type: model.EvChatAdminRead, UserID: c.Target.ID, ActorID: adminID, ByAdmin: true, Details: d,
	})
}

// chatComplaint читает жалобу на общение в чате; у жалоб других категорий диалога нет.
func chatComplaint(ctx context.Context, ex chatDB, id int64) (model.Complaint, error) {
	c, err := scanComplaint(ex.QueryRowContext(ctx, complaintSelect+` WHERE c.id = $1`, id))
	if err != nil {
		return c, mapErr(err)
	}
	if c.Category != model.CategoryChat {
		return c, model.Errf(400, "validation", "Переписка есть только у жалоб на общение в чате")
	}
	c.Mine = true
	return c, nil
}

// AdminComplaintEvidence — сообщения, прикреплённые к жалобе на общение (копии на момент подачи), от старых
// к новым. Доступно и после рассмотрения; чтение записывается в журнал.
func (q *Queries) AdminComplaintEvidence(ctx context.Context, adminID, id int64) (model.ComplaintChat, error) {
	var v model.ComplaintChat
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return v, err
	}
	defer tx.Rollback()

	c, err := chatComplaint(ctx, tx, id)
	if err != nil {
		return v, err
	}
	if v.Messages, err = complaintMessages(ctx, tx, id); err != nil {
		return v, err
	}
	if err := auditChatRead(ctx, tx, adminID, c, "evidence", len(v.Messages), 0); err != nil {
		return model.ComplaintChat{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.ComplaintChat{}, err
	}
	return v, nil
}

// AdminComplaintDialog — страница переписки по нерассмотренной жалобе: сообщения диалога до момента подачи
// жалобы (позже написанное недоступно) с id меньше before (0 — самые поздние), от старых к новым.
// Рассмотренная жалоба — 409 complaint_closed (остаются прикреплённые сообщения). Каждая страница пишется в журнал.
func (q *Queries) AdminComplaintDialog(ctx context.Context, adminID, id, before int64, limit int) (model.ComplaintChat, error) {
	v := model.ComplaintChat{Messages: []model.ComplaintMessage{}}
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

	c, err := chatComplaint(ctx, tx, id)
	if err != nil {
		return v, err
	}
	if c.Status != model.ComplaintOpen {
		return v, model.Errf(409, "complaint_closed",
			"Жалоба рассмотрена: вся переписка недоступна, остаются прикреплённые к жалобе сообщения")
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT m.id, m.sender_id, m.kind, m.body, m.lot_id, m.created_at
		FROM complaints c JOIN chat_messages m ON m.dialog_id = c.dialog_id AND m.id <= c.up_to_message_id
		WHERE c.id = $1 AND ($2::bigint = 0 OR m.id < $2::bigint)
		ORDER BY m.id DESC LIMIT $3`, id, before, limit+1)
	if err != nil {
		return v, err
	}
	if v.Messages, err = scanComplaintMessages(rows); err != nil {
		return v, err
	}
	if len(v.Messages) > limit {
		v.HasMore = true
		v.Messages = v.Messages[:limit]
	}
	for i, j := 0, len(v.Messages)-1; i < j; i, j = i+1, j-1 {
		v.Messages[i], v.Messages[j] = v.Messages[j], v.Messages[i]
	}
	if err := auditChatRead(ctx, tx, adminID, c, "dialog", len(v.Messages), before); err != nil {
		return model.ComplaintChat{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.ComplaintChat{}, err
	}
	return v, nil
}
