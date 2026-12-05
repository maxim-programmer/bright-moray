package db

import (
	"auction/model"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Уведомления. Создаются в той же транзакции, что и событие, которое их вызвало (одобрение лота,
// завершение аукциона, решение по жалобе…), а рассылаются по WebSocket уже после коммита:
// для этого функции слоя данных возвращают Outcome со всем, что нужно разослать.
//
// Отключённые пользователем типы (users.notify_off) не создаются вовсе, кроме обязательных
// (model.NotificationType.Mandatory). Уведомления с одинаковым group_key, пока непрочитаны,
// сливаются в одно: count растёт, текст и время обновляются.

// NewNotification — уведомление, которое нужно создать. Нулевые id объектов — NULL.
type NewNotification struct {
	UserID      int64
	Type        string
	Title       string
	Body        string
	LotID       int64
	DialogID    int64
	ComplaintID int64
	GroupKey    string // "" — без группировки
}

// Outcome — то, что нужно разослать после успешного коммита: системные сообщения чата и уведомления.
type Outcome struct {
	Chats []ChatSent
	Notes []model.Notification
}

// Merge добавляет к o содержимое other.
func (o *Outcome) Merge(other Outcome) {
	o.Chats = append(o.Chats, other.Chats...)
	o.Notes = append(o.Notes, other.Notes...)
}

func (o *Outcome) addNote(n *model.Notification) {
	if n != nil {
		o.Notes = append(o.Notes, *n)
	}
}

func (o *Outcome) addChat(c *ChatSent) {
	if c != nil {
		o.Chats = append(o.Chats, *c)
	}
}

// Empty: рассылать нечего.
func (o Outcome) Empty() bool { return len(o.Chats) == 0 && len(o.Notes) == 0 }

const noteCols = `id, user_id, type, title, body, lot_id, dialog_id, complaint_id, count, created_at, updated_at, read_at IS NOT NULL`

func scanNote(row interface{ Scan(...any) error }) (model.Notification, error) {
	var n model.Notification
	var lot, dialog, complaint sql.NullInt64
	var created, updated time.Time
	err := row.Scan(&n.ID, &n.UserID, &n.Type, &n.Title, &n.Body, &lot, &dialog, &complaint, &n.Count, &created, &updated, &n.Read)
	if err != nil {
		return n, err
	}
	for _, p := range []struct {
		src sql.NullInt64
		dst **int64
	}{{lot, &n.LotID}, {dialog, &n.DialogID}, {complaint, &n.ComplaintID}} {
		if p.src.Valid {
			v := p.src.Int64
			*p.dst = &v
		}
	}
	n.CreatedAt, n.UpdatedAt = ms(created), ms(updated)
	return n, nil
}

// notify создаёт уведомление (или обновляет непрочитанную группу). nil без ошибки — пользователь отключил
// этот тип уведомлений или пользователя нет.
func notify(ctx context.Context, ex chatDB, n NewNotification) (*model.Notification, error) {
	info, ok := model.NotificationTypeInfo(n.Type)
	if !ok {
		return nil, fmt.Errorf("unknown notification type %q", n.Type)
	}
	if n.UserID <= 0 {
		return nil, nil
	}
	group := sql.NullString{String: n.GroupKey, Valid: n.GroupKey != ""}
	note, err := scanNote(ex.QueryRowContext(ctx, `
		INSERT INTO notifications (user_id, type, title, body, lot_id, dialog_id, complaint_id, group_key)
		SELECT u.id, $2::text, $3::text, $4::text, $5::bigint, $6::bigint, $7::bigint, $8::text FROM users u
		WHERE u.id = $1 AND ($9::boolean OR NOT ($2::text = ANY (u.notify_off)))
		ON CONFLICT (user_id, group_key) WHERE read_at IS NULL AND group_key IS NOT NULL
		DO UPDATE SET count = notifications.count + 1, title = EXCLUDED.title, body = EXCLUDED.body,
		              updated_at = clock_timestamp()
		RETURNING `+noteCols,
		n.UserID, n.Type, n.Title, n.Body, nullID(n.LotID), nullID(n.DialogID), nullID(n.ComplaintID), group, info.Mandatory))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapErr(err)
	}
	return &note, nil
}

// Notify создаёт уведомления отдельными запросами (для событий вне транзакций, например ставок).
// Возвращает созданные; при ошибке — то, что успело создаться.
func (q *Queries) Notify(ctx context.Context, list ...NewNotification) ([]model.Notification, error) {
	var out []model.Notification
	for _, n := range list {
		note, err := notify(ctx, q.db, n)
		if err != nil {
			return out, err
		}
		if note != nil {
			out = append(out, *note)
		}
	}
	return out, nil
}

func unreadNotes(ctx context.Context, ex chatDB, uid int64) (int, error) {
	var n int
	err := ex.QueryRowContext(ctx, `SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND read_at IS NULL`, uid).Scan(&n)
	return n, err
}

// UnreadNotifications — сколько у пользователя непрочитанных уведомлений.
func (q *Queries) UnreadNotifications(ctx context.Context, uid int64) (int, error) {
	return unreadNotes(ctx, q.db, uid)
}

// ListNotifications — страница уведомлений: свежие (по последнему событию группы) сверху.
func (q *Queries) ListNotifications(ctx context.Context, uid int64, limit, offset int) (model.NotificationPage, error) {
	page := model.NotificationPage{Notifications: []model.Notification{}}
	if limit <= 0 {
		limit = model.NotificationPageSize
	}
	if limit > model.NotificationPageMax {
		limit = model.NotificationPageMax
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := q.db.QueryContext(ctx, `SELECT `+noteCols+` FROM notifications WHERE user_id = $1
		ORDER BY updated_at DESC, id DESC LIMIT $2 OFFSET $3`, uid, limit+1, offset)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		n, err := scanNote(rows)
		if err != nil {
			return page, err
		}
		page.Notifications = append(page.Notifications, n)
	}
	if err := rows.Err(); err != nil {
		return page, err
	}
	if len(page.Notifications) > limit {
		page.HasMore = true
		page.Notifications = page.Notifications[:limit]
	}
	page.Unread, err = unreadNotes(ctx, q.db, uid)
	return page, err
}

// MarkNotificationRead отмечает уведомление прочитанным и возвращает, сколько непрочитанных осталось.
// ErrNotFound — уведомления нет или оно чужое.
func (q *Queries) MarkNotificationRead(ctx context.Context, uid, id int64) (int, error) {
	res, err := q.db.ExecContext(ctx,
		`UPDATE notifications SET read_at = clock_timestamp() WHERE id = $1 AND user_id = $2 AND read_at IS NULL`, id, uid)
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists bool
		if err := q.db.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM notifications WHERE id = $1 AND user_id = $2)`, id, uid).Scan(&exists); err != nil {
			return 0, err
		}
		if !exists {
			return 0, ErrNotFound
		}
	}
	return unreadNotes(ctx, q.db, uid)
}

// MarkAllNotificationsRead отмечает прочитанными все уведомления пользователя (lotID > 0 — только
// по этому лоту: пользователь открыл его страницу и сам видит ставки). Возвращает, сколько
// непрочитанных осталось, и было ли что отмечать.
func (q *Queries) MarkAllNotificationsRead(ctx context.Context, uid, lotID int64) (unread int, changed bool, err error) {
	res, err := q.db.ExecContext(ctx, `
		UPDATE notifications SET read_at = clock_timestamp()
		WHERE user_id = $1 AND read_at IS NULL AND ($2::bigint = 0 OR lot_id = $2::bigint)`, uid, lotID)
	if err != nil {
		return 0, false, err
	}
	n, _ := res.RowsAffected()
	unread, err = unreadNotes(ctx, q.db, uid)
	return unread, n > 0, err
}

// DeleteOldNotifications удаляет прочитанные уведомления старше model.NotificationReadTTLDays
// и любые старше model.NotificationMaxTTLDays. Возвращает число удалённых.
func (q *Queries) DeleteOldNotifications(ctx context.Context) (int64, error) {
	res, err := q.db.ExecContext(ctx, `
		DELETE FROM notifications
		WHERE (read_at IS NOT NULL AND updated_at < clock_timestamp() - make_interval(days => $1))
		   OR updated_at < clock_timestamp() - make_interval(days => $2)`,
		model.NotificationReadTTLDays, model.NotificationMaxTTLDays)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// NotificationsOff возвращает типы уведомлений, которые пользователь отключил.
func (q *Queries) NotificationsOff(ctx context.Context, uid int64) ([]string, error) {
	var raw []byte
	err := q.db.QueryRowContext(ctx, `SELECT COALESCE(array_to_json(notify_off), '[]')::text FROM users WHERE id = $1`, uid).Scan(&raw)
	if err != nil {
		return nil, mapErr(err)
	}
	off := []string{}
	if err := json.Unmarshal(raw, &off); err != nil {
		return nil, err
	}
	return off, nil
}

// SetNotificationsOff сохраняет отключённые типы уведомлений (неизвестные и обязательные отбрасываются).
func (q *Queries) SetNotificationsOff(ctx context.Context, uid int64, off []string) ([]string, error) {
	clean := []string{}
	seen := map[string]bool{}
	for _, t := range off {
		if info, ok := model.NotificationTypeInfo(t); ok && !info.Mandatory && !seen[t] {
			seen[t] = true
			clean = append(clean, t)
		}
	}
	b, err := json.Marshal(clean)
	if err != nil {
		return nil, err
	}
	res, err := q.db.ExecContext(ctx, `
		UPDATE users SET notify_off = ARRAY(SELECT jsonb_array_elements_text($2::jsonb)) WHERE id = $1`, uid, string(b))
	if err != nil {
		return nil, mapErr(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return clean, nil
}
