package db

import (
	"auction/model"
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Рейтинг: меняется только через changeRating — внутри транзакции события, которое его вызвало
// (сделка состоялась, жалоба подтверждена, решение администратора). Каждое изменение пишется
// в историю (rating_changes) с причиной и в журнал событий, пользователь получает уведомление.
// Если рейтинг опустился ниже порога, аккаунт замораживается автоматически; срок заморозки
// назначает администратор.

// RatingInput — изменение рейтинга.
type RatingInput struct {
	UserID      int64
	Delta       int
	Kind        string // model.Rating*
	Reason      string // человекочитаемая причина: попадает в историю и уведомление
	LotID       int64
	ComplaintID int64
	ActorID     int64 // администратор; 0 — система
}

func changeRating(ctx context.Context, tx *sql.Tx, s model.Settings, in RatingInput) (Outcome, error) {
	var out Outcome
	if in.Delta == 0 {
		return out, nil
	}
	var rating int
	var role string
	var frozen bool
	if err := tx.QueryRowContext(ctx,
		`SELECT rating, role, `+frozenNowSQL+` FROM users u WHERE id = $1 FOR UPDATE`, in.UserID).
		Scan(&rating, &role, &frozen); err != nil {
		return out, mapErr(err)
	}
	next := rating + in.Delta
	if _, err := tx.ExecContext(ctx, `UPDATE users SET rating = $2 WHERE id = $1`, in.UserID, next); err != nil {
		return out, mapErr(err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO rating_changes (user_id, delta, rating_after, kind, reason, lot_id, complaint_id, actor_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		in.UserID, in.Delta, next, in.Kind, in.Reason, nullID(in.LotID), nullID(in.ComplaintID), nullID(in.ActorID)); err != nil {
		return out, mapErr(err)
	}
	d := map[string]any{"delta": in.Delta, "from": rating, "to": next, "kind": in.Kind, "reason": in.Reason}
	if in.ComplaintID > 0 {
		d["complaintId"] = in.ComplaintID
	}
	if err := insertEvent(ctx, tx, EventInput{
		Type: model.EvRatingChanged, UserID: in.UserID, ActorID: in.ActorID, LotID: in.LotID,
		ByAdmin: in.ActorID > 0, Details: d,
	}); err != nil {
		return out, err
	}
	note, err := notify(ctx, tx, NewNotification{
		UserID: in.UserID, Type: model.NoteRatingChanged,
		Title:  fmt.Sprintf("Рейтинг %+d", in.Delta),
		Body:   fmt.Sprintf("%s. Теперь ваш рейтинг: %d.", in.Reason, next),
		LotID:  in.LotID, ComplaintID: in.ComplaintID,
	})
	if err != nil {
		return out, err
	}
	out.addNote(note)

	if role != model.RoleAdmin && !frozen && in.Delta < 0 && next < s.RatingFreezeBelow {
		reason := fmt.Sprintf("Рейтинг %d опустился ниже порога %d. Срок заморозки назначит администратор", next, s.RatingFreezeBelow)
		if _, err := tx.ExecContext(ctx, `
			UPDATE users SET frozen_at = clock_timestamp(), frozen_reason = $2, frozen_by = NULL,
			                 frozen_until = NULL, frozen_auto = true
			WHERE id = $1`, in.UserID, reason); err != nil {
			return out, mapErr(err)
		}
		if err := insertEvent(ctx, tx, EventInput{
			Type: model.EvUserFrozen, UserID: in.UserID, LotID: in.LotID,
			Details: map[string]any{"reason": reason, "auto": true, "rating": next, "threshold": s.RatingFreezeBelow},
		}); err != nil {
			return out, err
		}
		note, err := notify(ctx, tx, NewNotification{
			UserID: in.UserID, Type: model.NoteAccountFrozen, Title: "Аккаунт заморожен",
			Body: reason + ". Пока заморозка действует, ставки, создание лотов и сообщения в чате недоступны.",
		})
		if err != nil {
			return out, err
		}
		out.addNote(note)
	}
	return out, nil
}

// AdjustRating — ручное изменение рейтинга администратором (причина обязательна).
func (q *Queries) AdjustRating(ctx context.Context, adminID, userID int64, delta int, reason string, s model.Settings) (Outcome, error) {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return Outcome{}, err
	}
	defer tx.Rollback()
	out, err := changeRating(ctx, tx, s, RatingInput{
		UserID: userID, Delta: delta, Kind: model.RatingAdmin, Reason: reason, ActorID: adminID,
	})
	if err != nil {
		return Outcome{}, err
	}
	return out, tx.Commit()
}

// RatingInfo — рейтинг пользователя, правила и страница истории (свежие сверху).
func (q *Queries) RatingInfo(ctx context.Context, uid int64, s model.Settings, limit, offset int) (model.RatingInfo, error) {
	info := model.RatingInfo{
		FreezeBelow: s.RatingFreezeBelow, DealReward: s.RatingDealReward, DealPenalty: s.RatingDealPenalty,
		Complaint: s.RatingComplaintPenalty, History: []model.RatingChange{},
	}
	var until sql.NullTime
	err := q.db.QueryRowContext(ctx, `
		SELECT rating, `+frozenNowSQL+`, frozen_auto, CASE WHEN `+frozenNowSQL+` THEN frozen_until END,
		       CASE WHEN `+frozenNowSQL+` THEN COALESCE(frozen_reason, '') ELSE '' END,
		       (SELECT COUNT(*) FROM rating_changes WHERE user_id = u.id)
		FROM users u WHERE id = $1`, uid).
		Scan(&info.Rating, &info.Frozen, &info.FrozenAuto, &until, &info.FrozenReason, &info.Total)
	if err != nil {
		return info, mapErr(err)
	}
	info.FrozenAuto = info.FrozenAuto && info.Frozen
	if until.Valid {
		v := ms(until.Time)
		info.FrozenUntil = &v
	}
	rows, err := q.db.QueryContext(ctx, `
		SELECT id, delta, rating_after, kind, reason, lot_id, complaint_id, actor_id IS NOT NULL, created_at
		FROM rating_changes WHERE user_id = $1
		ORDER BY created_at DESC, id DESC LIMIT $2 OFFSET $3`, uid, limit, offset)
	if err != nil {
		return info, err
	}
	defer rows.Close()
	for rows.Next() {
		var c model.RatingChange
		var lot, complaint sql.NullInt64
		var created time.Time
		if err := rows.Scan(&c.ID, &c.Delta, &c.RatingAfter, &c.Kind, &c.Reason, &lot, &complaint, &c.ByAdmin, &created); err != nil {
			return info, err
		}
		c.KindLabel = model.RatingKindLabel(c.Kind)
		if lot.Valid {
			v := lot.Int64
			c.LotID = &v
		}
		if complaint.Valid {
			v := complaint.Int64
			c.ComplaintID = &v
		}
		c.CreatedAt = ms(created)
		info.History = append(info.History, c)
	}
	return info, rows.Err()
}
