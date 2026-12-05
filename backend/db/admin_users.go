package db

import (
	"auction/model"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// UserAccess возвращает роль, признак блокировки и момент последнего отзыва сессий (ErrNotFound — пользователя нет).
func (q *Queries) UserAccess(ctx context.Context, id int64) (Access, error) {
	var a Access
	var after sql.NullTime
	err := q.db.QueryRowContext(ctx,
		`SELECT role, blocked_at IS NOT NULL, tokens_valid_after FROM users WHERE id = $1`, id).Scan(&a.Role, &a.Blocked, &after)
	if after.Valid {
		a.ValidAfter = after.Time
	}
	return a, mapErr(err)
}

// BlockedReason возвращает причину блокировки; пустая строка — причина не указана
// (или пользователь не заблокирован). ErrNotFound — пользователя нет.
func (q *Queries) BlockedReason(ctx context.Context, id int64) (string, error) {
	var reason string
	err := q.db.QueryRowContext(ctx,
		`SELECT COALESCE(blocked_reason, '') FROM users WHERE id = $1`, id).Scan(&reason)
	return reason, mapErr(err)
}

const adminUserSelect = `SELECT u.id, u.username, u.name, COALESCE(u.dorm_id, 0), u.created_at,
	u.role, u.blocked_at, COALESCE(u.blocked_reason, ''), u.blocked_by,
	u.frozen_at, COALESCE(u.frozen_reason, ''), u.frozen_by, u.frozen_until, u.frozen_auto, u.rating,
	(SELECT COUNT(*) FROM lots WHERE author_id = u.id),
	(SELECT COUNT(*) FROM bids WHERE user_id = u.id),
	(SELECT MAX(e.created_at) FROM events e WHERE e.user_id = u.id OR e.actor_id = u.id)
	FROM users u`

func scanAdminUser(row interface{ Scan(...any) error }) (model.AdminUser, error) {
	var u model.AdminUser
	var created time.Time
	var blockedAt, frozenAt, frozenUntil, last sql.NullTime
	var blockedBy, frozenBy sql.NullInt64
	err := row.Scan(&u.ID, &u.Username, &u.Name, &u.DormID, &created,
		&u.Role, &blockedAt, &u.BlockedReason, &blockedBy,
		&frozenAt, &u.FrozenReason, &frozenBy, &frozenUntil, &u.FrozenAuto, &u.Rating,
		&u.LotsCount, &u.BidsCount, &last)
	if err != nil {
		return u, err
	}
	u.CreatedAt = ms(created)
	u.IsBlocked = blockedAt.Valid
	u.Blocked = blockedAt.Valid
	if blockedAt.Valid {
		v := ms(blockedAt.Time)
		u.BlockedAt = &v
	}
	if blockedBy.Valid {
		v := blockedBy.Int64
		u.BlockedBy = &v
	}
	// заморозка с вышедшим сроком уже не действует (фоновая задача снимет её в течение минуты)
	u.Frozen = frozenAt.Valid && (!frozenUntil.Valid || frozenUntil.Time.After(time.Now()))
	if u.Frozen {
		v := ms(frozenAt.Time)
		u.FrozenAt = &v
		if frozenUntil.Valid {
			t := ms(frozenUntil.Time)
			u.FrozenUntil = &t
		}
	} else {
		u.FrozenReason, u.FrozenAuto = "", false
	}
	if frozenBy.Valid {
		v := frozenBy.Int64
		u.FrozenBy = &v
	}
	if last.Valid {
		v := ms(last.Time)
		u.LastActivity = &v
	}
	return u, nil
}

func userWhere(f model.UserFilter) (string, []any) {
	var conds []string
	var args []any
	next := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
		p := next("%" + r.Replace(q) + "%")
		cond := fmt.Sprintf("(u.username ILIKE %s OR u.name ILIKE %s", p, p)
		if id, err := strconv.ParseInt(q, 10, 64); err == nil && id > 0 {
			cond += " OR u.id = " + next(id)
		}
		conds = append(conds, cond+")")
	}
	switch f.Role {
	case model.RoleUser, model.RoleAdmin:
		conds = append(conds, "u.role = "+next(f.Role))
	}
	switch f.Blocked {
	case "true":
		conds = append(conds, "u.blocked_at IS NOT NULL")
	case "false":
		conds = append(conds, "u.blocked_at IS NULL")
	}
	switch f.Frozen {
	case "true":
		conds = append(conds, frozenNowSQL)
	case "false":
		conds = append(conds, "NOT "+frozenNowSQL)
	case "auto":
		conds = append(conds, frozenNowSQL+" AND u.frozen_auto")
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// ListUsers возвращает страницу пользователей (новые сверху) и общее число по фильтру.
func (q *Queries) ListUsers(ctx context.Context, f model.UserFilter, limit, offset int) ([]model.AdminUser, int, error) {
	where, args := userWhere(f)
	var total int
	if err := q.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users u`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	query := adminUserSelect + where +
		fmt.Sprintf(" ORDER BY u.id DESC LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2)
	args = append(args, limit, offset)
	rows, err := q.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	users := make([]model.AdminUser, 0)
	for rows.Next() {
		u, err := scanAdminUser(rows)
		if err != nil {
			return nil, 0, err
		}
		users = append(users, u)
	}
	return users, total, rows.Err()
}

func (q *Queries) GetAdminUser(ctx context.Context, id int64) (model.AdminUser, error) {
	u, err := scanAdminUser(q.db.QueryRowContext(ctx, adminUserSelect+` WHERE u.id = $1`, id))
	return u, mapErr(err)
}

// BlockUser блокирует пользователя и отзывает все его сессии. Администратора заблокировать нельзя.
func (q *Queries) BlockUser(ctx context.Context, adminID, userID int64, reason string) error {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := blockUser(ctx, tx, adminID, userID, reason, nil); err != nil {
		return err
	}
	return tx.Commit()
}

// blockUser — блокировка внутри транзакции; extra дополняет запись журнала (например, id жалобы).
func blockUser(ctx context.Context, tx *sql.Tx, adminID, userID int64, reason string, extra map[string]any) error {
	var role string
	var blocked bool
	err := tx.QueryRowContext(ctx,
		`SELECT role, blocked_at IS NOT NULL FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&role, &blocked)
	if err != nil {
		return mapErr(err)
	}
	switch {
	case role == model.RoleAdmin:
		return model.Errf(409, "forbidden_target", "Администратора заблокировать нельзя")
	case blocked:
		return model.Errf(409, "already_blocked", "Пользователь уже заблокирован")
	}
	r := sql.NullString{String: reason, Valid: reason != ""}
	if _, err := tx.ExecContext(ctx,
		`UPDATE users SET blocked_at = now(), blocked_reason = $2, blocked_by = $3 WHERE id = $1`,
		userID, r, adminID); err != nil {
		return mapErr(err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE refresh_tokens SET revoked_at = clock_timestamp(), revoked_reason = $2
		WHERE user_id = $1 AND revoked_at IS NULL`, userID, RevokeBlocked); err != nil {
		return err
	}
	d := map[string]any{"reason": reason}
	for k, v := range extra {
		d[k] = v
	}
	return insertEvent(ctx, tx, EventInput{
		Type: model.EvUserBlocked, UserID: userID, ActorID: adminID, ByAdmin: true, Details: d,
	})
}

// UnblockUser снимает блокировку.
func (q *Queries) UnblockUser(ctx context.Context, adminID, userID int64) error {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var blocked bool
	err = tx.QueryRowContext(ctx,
		`SELECT blocked_at IS NOT NULL FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&blocked)
	if err != nil {
		return mapErr(err)
	}
	if !blocked {
		return model.Errf(409, "not_blocked", "Пользователь не заблокирован")
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE users SET blocked_at = NULL, blocked_reason = NULL, blocked_by = NULL WHERE id = $1`, userID); err != nil {
		return mapErr(err)
	}
	if err := insertEvent(ctx, tx, EventInput{
		Type: model.EvUserUnblocked, UserID: userID, ActorID: adminID, ByAdmin: true,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// FreezeUser замораживает аккаунт: пользователь входит и смотрит, но не делает ставок, не создаёт
// лотов и не пишет в чат. until — когда заморозка снимется сама (нулевое — бессрочно, до решения
// администратора). Администратора заморозить нельзя. Пользователь получает уведомление.
func (q *Queries) FreezeUser(ctx context.Context, adminID, userID int64, reason string, until time.Time) (Outcome, error) {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return Outcome{}, err
	}
	defer tx.Rollback()
	out, err := freezeUser(ctx, tx, adminID, userID, reason, until, nil)
	if err != nil {
		return Outcome{}, err
	}
	return out, tx.Commit()
}

// freezeUser — заморозка внутри транзакции; extra дополняет запись журнала.
func freezeUser(ctx context.Context, tx *sql.Tx, adminID, userID int64, reason string, until time.Time, extra map[string]any) (Outcome, error) {
	var out Outcome
	var role string
	var frozen bool
	err := tx.QueryRowContext(ctx,
		`SELECT role, `+frozenNowSQL+` FROM users u WHERE id = $1 FOR UPDATE`, userID).Scan(&role, &frozen)
	if err != nil {
		return out, mapErr(err)
	}
	switch {
	case role == model.RoleAdmin:
		return out, model.Errf(409, "forbidden_target", "Администратора заморозить нельзя")
	case frozen:
		return out, model.Errf(409, "already_frozen", "Пользователь уже заморожен")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE users SET frozen_at = clock_timestamp(), frozen_reason = $2, frozen_by = $3, frozen_until = $4, frozen_auto = false
		WHERE id = $1`, userID, reasonArg(reason), adminID, nullTime(until)); err != nil {
		return out, mapErr(err)
	}
	d := map[string]any{"reason": reason}
	if !until.IsZero() {
		d["until"] = ms(until)
	}
	for k, v := range extra {
		d[k] = v
	}
	if err := insertEvent(ctx, tx, EventInput{
		Type: model.EvUserFrozen, UserID: userID, ActorID: adminID, ByAdmin: true, Details: d,
	}); err != nil {
		return out, err
	}
	note, err := notify(ctx, tx, NewNotification{
		UserID: userID, Type: model.NoteAccountFrozen, Title: "Аккаунт заморожен",
		Body: freezeBody(reason, until),
	})
	if err != nil {
		return out, err
	}
	out.addNote(note)
	return out, nil
}

// freezeBody — текст уведомления о заморозке. Дата — в UTC+3 (сервис работает в одном городе);
// точное время клиент видит в профиле.
func freezeBody(reason string, until time.Time) string {
	b := "Ставки, создание лотов и сообщения в чате недоступны"
	if until.IsZero() {
		b += " до решения администратора."
	} else {
		b += " до " + until.In(time.FixedZone("MSK", 3*3600)).Format("02.01.2006 15:04") + " (МСК)."
	}
	if reason != "" {
		b += " Причина: " + reason
	}
	return b
}

func nullTime(t time.Time) sql.NullTime {
	return sql.NullTime{Time: t, Valid: !t.IsZero()}
}

// SetFreezeTerm назначает (или меняет) срок заморозки: until — когда она снимется сама,
// нулевое — бессрочно. Так администратор решает судьбу автоматически замороженных.
func (q *Queries) SetFreezeTerm(ctx context.Context, adminID, userID int64, until time.Time) (Outcome, error) {
	var out Outcome
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()

	var frozen bool
	var reason string
	err = tx.QueryRowContext(ctx,
		`SELECT `+frozenNowSQL+`, COALESCE(frozen_reason, '') FROM users u WHERE id = $1 FOR UPDATE`, userID).Scan(&frozen, &reason)
	if err != nil {
		return out, mapErr(err)
	}
	if !frozen {
		return out, model.Errf(409, "not_frozen", "Пользователь не заморожен")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET frozen_until = $2 WHERE id = $1`, userID, nullTime(until)); err != nil {
		return out, mapErr(err)
	}
	d := map[string]any{"until": nil}
	if !until.IsZero() {
		d["until"] = ms(until)
	}
	if err := insertEvent(ctx, tx, EventInput{
		Type: model.EvUserFreezeTerm, UserID: userID, ActorID: adminID, ByAdmin: true, Details: d,
	}); err != nil {
		return out, err
	}
	note, err := notify(ctx, tx, NewNotification{
		UserID: userID, Type: model.NoteAccountFrozen, Title: "Срок заморозки назначен",
		Body: freezeBody(reason, until),
	})
	if err != nil {
		return out, err
	}
	out.addNote(note)
	return out, tx.Commit()
}

// unfreeze снимает заморозку внутри транзакции: adminID = 0 — срок истёк.
func unfreeze(ctx context.Context, tx *sql.Tx, adminID, userID int64) (Outcome, error) {
	var out Outcome
	if _, err := tx.ExecContext(ctx, `
		UPDATE users SET frozen_at = NULL, frozen_reason = NULL, frozen_by = NULL, frozen_until = NULL, frozen_auto = false
		WHERE id = $1`, userID); err != nil {
		return out, mapErr(err)
	}
	ev := EventInput{Type: model.EvUserUnfrozen, UserID: userID, ActorID: adminID, ByAdmin: adminID > 0}
	body := "Заморозку снял администратор. Ставки, создание лотов и чат снова доступны."
	if adminID == 0 {
		ev.Details = map[string]any{"expired": true}
		body = "Срок заморозки истёк. Ставки, создание лотов и чат снова доступны."
	}
	if err := insertEvent(ctx, tx, ev); err != nil {
		return out, err
	}
	note, err := notify(ctx, tx, NewNotification{
		UserID: userID, Type: model.NoteAccountUnfrozen, Title: "Заморозка снята", Body: body,
	})
	if err != nil {
		return out, err
	}
	out.addNote(note)
	return out, nil
}

// UnfreezeUser снимает заморозку.
func (q *Queries) UnfreezeUser(ctx context.Context, adminID, userID int64) (Outcome, error) {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return Outcome{}, err
	}
	defer tx.Rollback()

	var frozen bool
	err = tx.QueryRowContext(ctx,
		`SELECT `+frozenNowSQL+` FROM users u WHERE id = $1 FOR UPDATE`, userID).Scan(&frozen)
	if err != nil {
		return Outcome{}, mapErr(err)
	}
	if !frozen {
		return Outcome{}, model.Errf(409, "not_frozen", "Пользователь не заморожен")
	}
	out, err := unfreeze(ctx, tx, adminID, userID)
	if err != nil {
		return Outcome{}, err
	}
	return out, tx.Commit()
}

// UnfreezeExpired снимает заморозки с вышедшим сроком. При ошибке возвращает то, что успело сняться.
func (q *Queries) UnfreezeExpired(ctx context.Context) (Outcome, error) {
	var out Outcome
	rows, err := q.db.QueryContext(ctx,
		`SELECT id FROM users WHERE frozen_at IS NOT NULL AND frozen_until <= clock_timestamp() ORDER BY id LIMIT 500`)
	if err != nil {
		return out, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return out, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	for _, id := range ids {
		o, err := q.unfreezeIfExpired(ctx, id)
		if err != nil {
			return out, err
		}
		out.Merge(o)
	}
	return out, nil
}

func (q *Queries) unfreezeIfExpired(ctx context.Context, id int64) (Outcome, error) {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return Outcome{}, err
	}
	defer tx.Rollback()
	var expired bool
	// перепроверяем под блокировкой: администратор мог продлить срок
	err = tx.QueryRowContext(ctx, `
		SELECT COALESCE(frozen_at IS NOT NULL AND frozen_until <= clock_timestamp(), false)
		FROM users WHERE id = $1 FOR UPDATE`, id).Scan(&expired)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !expired) {
		return Outcome{}, nil // пользователь удалён или срок продлён
	}
	if err != nil {
		return Outcome{}, err
	}
	out, err := unfreeze(ctx, tx, 0, id)
	if err != nil {
		return Outcome{}, err
	}
	return out, tx.Commit()
}

// UserBids — история ставок пользователя (новые сверху) и общее число ставок.
func (q *Queries) UserBids(ctx context.Context, userID int64, limit, offset int) ([]model.UserBid, int, error) {
	var exists bool
	if err := q.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id = $1)`, userID).Scan(&exists); err != nil {
		return nil, 0, err
	}
	if !exists {
		return nil, 0, ErrNotFound
	}
	var total int
	if err := q.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM bids WHERE user_id = $1`, userID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.db.QueryContext(ctx, `
		SELECT b.id, b.lot_id, l.title,
		       (CASE WHEN l.status = 'active' AND l.ends_at <= now() THEN 'finished' ELSE l.status END),
		       b.amount, b.created_at,
		       b.id = (SELECT id FROM bids WHERE lot_id = l.id ORDER BY amount DESC, id ASC LIMIT 1)
		FROM bids b JOIN lots l ON l.id = b.lot_id
		WHERE b.user_id = $1
		ORDER BY b.created_at DESC, b.id DESC LIMIT $2 OFFSET $3`, userID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]model.UserBid, 0)
	for rows.Next() {
		var b model.UserBid
		var created time.Time
		if err := rows.Scan(&b.ID, &b.LotID, &b.LotTitle, &b.LotStatus, &b.Amount, &created, &b.Leading); err != nil {
			return nil, 0, err
		}
		b.CreatedAt = ms(created)
		out = append(out, b)
	}
	return out, total, rows.Err()
}

func itoa(n int) string { return strconv.Itoa(n) }
