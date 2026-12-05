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

// Жалобы на участников торгов. Подаются после окончания аукциона одним из его участников (продавец
// или сделавший ставку) на другого участника, по одной на лот от одного автора. К жалобе прикладываются
// описание, скриншоты и (по желанию) копия последних сообщений переписки сторон. Администратор
// принимает или отклоняет жалобу с комментарием; последствия (рейтинг, заморозка, блокировка)
// применяются в той же транзакции, обе стороны получают уведомление.

// NewComplaint — жалоба, которую подаёт пользователь (поля уже проверены обработчиком).
type NewComplaint struct {
	LotID       int64
	TargetID    int64
	Type        string
	Description string
	Images      []model.LotImage
	AttachChat  bool
}

const complaintSelect = `
SELECT c.id, c.lot_id, l.title, c.type, c.status, c.description, c.created_at, c.resolved_at, c.resolved_by,
       COALESCE(c.resolution, ''), c.rating_delta, COALESCE(c.sanction, ''), c.sanction_until,
       a.id, a.username, a.name, t.id, t.username, t.name,
       (SELECT COUNT(*) FROM complaint_messages m WHERE m.complaint_id = c.id)
FROM complaints c
JOIN lots l ON l.id = c.lot_id
JOIN users a ON a.id = c.author_id
JOIN users t ON t.id = c.target_id`

func scanComplaint(row interface{ Scan(...any) error }) (model.Complaint, error) {
	var c model.Complaint
	var created time.Time
	var resolvedAt, until sql.NullTime
	var resolvedBy, delta sql.NullInt64
	err := row.Scan(&c.ID, &c.LotID, &c.LotTitle, &c.Type, &c.Status, &c.Description, &created, &resolvedAt, &resolvedBy,
		&c.Resolution, &delta, &c.Sanction, &until,
		&c.Author.ID, &c.Author.Username, &c.Author.Name, &c.Target.ID, &c.Target.Username, &c.Target.Name,
		&c.MessagesCount)
	if err != nil {
		return c, err
	}
	c.TypeLabel = model.ComplaintTypeLabel(c.Type)
	c.CreatedAt = ms(created)
	if resolvedAt.Valid {
		v := ms(resolvedAt.Time)
		c.ResolvedAt = &v
	}
	if resolvedBy.Valid {
		v := resolvedBy.Int64
		c.ResolvedBy = &v
	}
	if delta.Valid {
		v := int(delta.Int64)
		c.RatingDelta = &v
	}
	if until.Valid {
		v := ms(until.Time)
		c.SanctionUntil = &v
	}
	return c, nil
}

// complaintEvidence дочитывает скриншоты и фрагмент переписки.
func complaintEvidence(ctx context.Context, ex chatDB, c *model.Complaint) error {
	rows, err := ex.QueryContext(ctx,
		`SELECT path, thumb_path FROM complaint_images WHERE complaint_id = $1 ORDER BY position`, c.ID)
	if err != nil {
		return err
	}
	c.Images = []model.LotImage{}
	for rows.Next() {
		var im model.LotImage
		if err := rows.Scan(&im.URL, &im.Thumb); err != nil {
			rows.Close()
			return err
		}
		c.Images = append(c.Images, im)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = ex.QueryContext(ctx, `
		SELECT message_id, sender_id, kind, body, created_at FROM complaint_messages
		WHERE complaint_id = $1 ORDER BY message_id`, c.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	c.Messages = []model.ComplaintMessage{}
	for rows.Next() {
		var m model.ComplaintMessage
		var sender sql.NullInt64
		var created time.Time
		if err := rows.Scan(&m.ID, &sender, &m.Kind, &m.Body, &created); err != nil {
			return err
		}
		if sender.Valid {
			v := sender.Int64
			m.SenderID = &v
		}
		m.CreatedAt = ms(created)
		c.Messages = append(c.Messages, m)
	}
	return rows.Err()
}

// lotParticipant: продавец или сделал хотя бы одну ставку.
func lotParticipant(ctx context.Context, tx *sql.Tx, lotID, author, uid int64) (bool, error) {
	if uid == author {
		return true, nil
	}
	var ok bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM bids WHERE lot_id = $1 AND user_id = $2)`, lotID, uid).Scan(&ok)
	return ok, err
}

// CreateComplaint подаёт жалобу. Правила:
//   - лот закончился (торги завершены или отменены);
//   - автор и тот, на кого жалуются, — участники лота (продавец или делали ставки), не одно лицо;
//   - «не вышел на связь» — только между продавцом и победителем; «запрещённый товар» — только на продавца;
//     «подозрительные ставки» — только на того, кто делал ставки;
//   - одна жалоба на лот от одного автора (409 already_complained), не больше model.ComplaintsPerDay в сутки.
func (q *Queries) CreateComplaint(ctx context.Context, uid int64, n NewComplaint) (model.Complaint, error) {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return model.Complaint{}, err
	}
	defer tx.Rollback()

	l, err := lockLot(ctx, tx, n.LotID)
	if err != nil {
		return model.Complaint{}, err
	}
	if !l.public() && l.Author != uid {
		return model.Complaint{}, ErrNotFound
	}
	if !l.finishedNow() && l.Status != model.StatusCancelled {
		return model.Complaint{}, model.Errf(409, "lot_not_finished", "Пожаловаться можно после окончания торгов")
	}
	if n.TargetID == uid {
		return model.Complaint{}, model.Errf(400, "validation", "Нельзя пожаловаться на себя")
	}
	me, err := lotParticipant(ctx, tx, n.LotID, l.Author, uid)
	if err != nil {
		return model.Complaint{}, err
	}
	if !me {
		return model.Complaint{}, model.Errf(403, "not_participant", "Пожаловаться могут только участники торгов: продавец и те, кто делал ставки")
	}
	target, err := lotParticipant(ctx, tx, n.LotID, l.Author, n.TargetID)
	if err != nil {
		return model.Complaint{}, err
	}
	if !target {
		return model.Complaint{}, model.Errf(400, "validation", "Пожаловаться можно только на участника этих торгов")
	}
	switch n.Type {
	case model.ComplaintNoContact:
		winner, _, ok, err := leaderOf(ctx, tx, n.LotID)
		if err != nil {
			return model.Complaint{}, err
		}
		pair := ok && l.finishedNow() && ((uid == l.Author && n.TargetID == winner) || (uid == winner && n.TargetID == l.Author))
		if !pair {
			return model.Complaint{}, model.Errf(400, "validation", "«Не вышел на связь» — жалоба продавца на победителя или победителя на продавца")
		}
	case model.ComplaintProhibited:
		if n.TargetID != l.Author {
			return model.Complaint{}, model.Errf(400, "validation", "«Запрещённый товар» — жалоба на продавца лота")
		}
	case model.ComplaintSuspicious:
		if n.TargetID == l.Author {
			var bid bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM bids WHERE lot_id = $1 AND user_id = $2)`,
				n.LotID, n.TargetID).Scan(&bid); err != nil {
				return model.Complaint{}, err
			}
			if !bid {
				return model.Complaint{}, model.Errf(400, "validation", "«Подозрительные ставки» — жалоба на того, кто делал ставки")
			}
		}
	case model.ComplaintOther:
	default:
		return model.Complaint{}, model.Errf(400, "validation", "Неизвестный тип жалобы")
	}

	// лимит в сутки: строка автора блокируется, параллельные запросы считаются честно
	var recent int
	if err := tx.QueryRowContext(ctx, `
		SELECT (SELECT COUNT(*) FROM complaints WHERE author_id = u.id AND created_at > clock_timestamp() - interval '1 day')
		FROM users u WHERE u.id = $1 FOR NO KEY UPDATE OF u`, uid).Scan(&recent); err != nil {
		return model.Complaint{}, mapErr(err)
	}
	if recent >= model.ComplaintsPerDay {
		return model.Complaint{}, model.Errf(429, "rate_limited", "Слишком много жалоб за сутки. Попробуйте завтра")
	}

	var id int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO complaints (lot_id, author_id, target_id, type, description) VALUES ($1, $2, $3, $4, $5)
		RETURNING id`, n.LotID, uid, n.TargetID, n.Type, n.Description).Scan(&id)
	if errors.Is(mapErr(err), ErrConflict) {
		return model.Complaint{}, model.Errf(409, "already_complained", "Вы уже подавали жалобу по этому лоту")
	}
	if err != nil {
		return model.Complaint{}, mapErr(err)
	}
	for i, im := range n.Images {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO complaint_images (complaint_id, position, path, thumb_path) VALUES ($1, $2, $3, $4)`,
			id, i, im.URL, im.Thumb); err != nil {
			return model.Complaint{}, mapErr(err)
		}
	}
	var attached int64
	if n.AttachChat {
		lo, hi := orderedPair(uid, n.TargetID)
		res, err := tx.ExecContext(ctx, `
			INSERT INTO complaint_messages (complaint_id, message_id, sender_id, kind, body, created_at)
			SELECT $1, m.id, m.sender_id, m.kind, m.body, m.created_at FROM chat_messages m
			JOIN chat_dialogs d ON d.id = m.dialog_id
			WHERE d.user_lo = $2 AND d.user_hi = $3
			ORDER BY m.id DESC LIMIT $4`, id, lo, hi, model.ComplaintChatMessages)
		if err != nil {
			return model.Complaint{}, mapErr(err)
		}
		attached, _ = res.RowsAffected()
	}
	if err := insertEvent(ctx, tx, EventInput{
		Type: model.EvComplaintCreated, UserID: n.TargetID, ActorID: uid, LotID: n.LotID,
		Details: map[string]any{"complaintId": id, "type": n.Type, "images": len(n.Images), "messages": attached},
	}); err != nil {
		return model.Complaint{}, err
	}
	c, err := scanComplaint(tx.QueryRowContext(ctx, complaintSelect+` WHERE c.id = $1`, id))
	if err != nil {
		return c, mapErr(err)
	}
	if err := complaintEvidence(ctx, tx, &c); err != nil {
		return c, err
	}
	c.Mine = true
	return c, tx.Commit()
}

// GetComplaint — жалоба глазами viewer: автор (и администратор, admin = true) видит всё, тот, на кого
// жаловались, — без описания и доказательств. Остальным — ErrNotFound.
func (q *Queries) GetComplaint(ctx context.Context, viewer, id int64, admin bool) (model.Complaint, error) {
	c, err := scanComplaint(q.db.QueryRowContext(ctx, complaintSelect+` WHERE c.id = $1`, id))
	if err != nil {
		return c, mapErr(err)
	}
	switch {
	case admin || viewer == c.Author.ID:
		c.Mine = true
		err = complaintEvidence(ctx, q.db, &c)
	case viewer == c.Target.ID:
		c.Description, c.MessagesCount = "", 0
	default:
		return model.Complaint{}, ErrNotFound
	}
	return c, err
}

// MyComplaints — жалобы, поданные пользователем, и жалобы на него (свежие сверху), без доказательств.
func (q *Queries) MyComplaints(ctx context.Context, uid int64, limit, offset int) ([]model.Complaint, int, error) {
	var total int
	if err := q.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM complaints WHERE author_id = $1 OR target_id = $1`, uid).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.db.QueryContext(ctx, complaintSelect+`
		WHERE c.author_id = $1 OR c.target_id = $1
		ORDER BY c.created_at DESC, c.id DESC LIMIT $2 OFFSET $3`, uid, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []model.Complaint{}
	for rows.Next() {
		c, err := scanComplaint(rows)
		if err != nil {
			return nil, 0, err
		}
		c.Mine = c.Author.ID == uid
		if !c.Mine {
			c.Description, c.MessagesCount = "", 0
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

// ListComplaints — очередь администратора: открытые — старые сверху (по очереди), рассмотренные — свежие сверху.
func (q *Queries) ListComplaints(ctx context.Context, f model.ComplaintFilter, limit, offset int) ([]model.Complaint, int, error) {
	var conds []string
	var args []any
	next := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	if f.Status != "" {
		conds = append(conds, "c.status = "+next(f.Status))
	}
	if f.Type != "" {
		conds = append(conds, "c.type = "+next(f.Type))
	}
	if f.UserID > 0 {
		p := next(f.UserID)
		conds = append(conds, "(c.author_id = "+p+" OR c.target_id = "+p+")")
	}
	if f.LotID > 0 {
		conds = append(conds, "c.lot_id = "+next(f.LotID))
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	var total int
	if err := q.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM complaints c`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	order := " ORDER BY c.created_at DESC, c.id DESC"
	if f.Status == model.ComplaintOpen {
		order = " ORDER BY c.created_at, c.id"
	}
	query := complaintSelect + where + order + fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2)
	args = append(args, limit, offset)
	rows, err := q.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []model.Complaint{}
	for rows.Next() {
		c, err := scanComplaint(rows)
		if err != nil {
			return nil, 0, err
		}
		c.Mine = true
		out = append(out, c)
	}
	return out, total, rows.Err()
}

// ComplaintDecision — решение администратора.
type ComplaintDecision struct {
	Accept   bool
	Comment  string    // обязателен: виден обеим сторонам
	Penalty  bool      // списать рейтинг (при принятии)
	Sanction string    // "" | model.SanctionFreeze | model.SanctionBlock
	Until    time.Time // срок заморозки (нулевое — бессрочно)
}

// ComplaintResolution — итог рассмотрения.
type ComplaintResolution struct {
	Complaint model.Complaint
	Out       Outcome
	Blocked   int64 // заблокированный пользователь: его соединения нужно закрыть (0 — нет)
}

// ResolveComplaint принимает или отклоняет жалобу. При принятии: «не вышел на связь» срывает незакрытую
// сделку и списывает рейтинг за срыв, остальные типы (и случай, когда сделки уже нет) — за подтверждённую
// жалобу; затем, если выбрано, заморозка или блокировка. Всё — в одной транзакции.
func (q *Queries) ResolveComplaint(ctx context.Context, adminID, id int64, d ComplaintDecision, s model.Settings) (ComplaintResolution, error) {
	var res ComplaintResolution
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback()

	var lotID, author, target int64
	var typ, status, title string
	err = tx.QueryRowContext(ctx, `
		SELECT c.lot_id, c.author_id, c.target_id, c.type, c.status, l.title
		FROM complaints c JOIN lots l ON l.id = c.lot_id
		WHERE c.id = $1 FOR UPDATE OF c`, id).Scan(&lotID, &author, &target, &typ, &status, &title)
	if err != nil {
		return res, mapErr(err)
	}
	if status != model.ComplaintOpen {
		return res, model.Errf(409, "already_resolved", "Жалоба уже рассмотрена")
	}
	if target == adminID && d.Accept && d.Sanction != "" {
		return res, model.Errf(409, "forbidden_target", "Нельзя применить санкции к самому себе")
	}

	newStatus := model.ComplaintRejected
	var delta sql.NullInt64
	var sanction sql.NullString
	var until sql.NullTime
	if d.Accept {
		newStatus = model.ComplaintAccepted
		if d.Penalty {
			applied := 0
			failed := false
			if typ == model.ComplaintNoContact {
				o, ok, dl, err := failDeal(ctx, tx, lotID, target, adminID, id, s)
				if err != nil {
					return res, err
				}
				res.Out.Merge(o)
				failed, applied = ok, dl
			}
			if !failed && s.RatingComplaintPenalty > 0 {
				o, err := changeRating(ctx, tx, s, RatingInput{
					UserID: target, Delta: -s.RatingComplaintPenalty, Kind: model.RatingComplaint,
					Reason: fmt.Sprintf("Подтверждённая жалоба «%s» по лоту «%s»", model.ComplaintTypeLabel(typ), title),
					LotID:  lotID, ComplaintID: id, ActorID: adminID,
				})
				if err != nil {
					return res, err
				}
				res.Out.Merge(o)
				applied = -s.RatingComplaintPenalty
			}
			if applied != 0 {
				delta = sql.NullInt64{Int64: int64(applied), Valid: true}
			}
		}
		extra := map[string]any{"complaintId": id}
		reason := fmt.Sprintf("Жалоба №%d: %s", id, d.Comment)
		switch d.Sanction {
		case model.SanctionFreeze:
			o, err := freezeOrExtend(ctx, tx, adminID, target, reason, d.Until, extra)
			if err != nil {
				return res, err
			}
			res.Out.Merge(o)
			sanction = sql.NullString{String: d.Sanction, Valid: true}
			until = nullTime(d.Until)
		case model.SanctionBlock:
			if err := blockUser(ctx, tx, adminID, target, reason, extra); err != nil {
				var ae *model.APIError
				if !errors.As(err, &ae) || ae.Code != "already_blocked" {
					return res, err
				}
			}
			res.Blocked = target
			sanction = sql.NullString{String: d.Sanction, Valid: true}
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE complaints SET status = $2, resolved_at = clock_timestamp(), resolved_by = $3, resolution = $4,
		       rating_delta = $5, sanction = $6, sanction_until = $7
		WHERE id = $1`, id, newStatus, adminID, d.Comment, delta, sanction, until); err != nil {
		return res, mapErr(err)
	}
	ev := map[string]any{"complaintId": id, "type": typ, "decision": newStatus, "comment": d.Comment, "authorId": author}
	if delta.Valid {
		ev["ratingDelta"] = delta.Int64
	}
	if sanction.Valid {
		ev["sanction"] = sanction.String
	}
	if err := insertEvent(ctx, tx, EventInput{
		Type: model.EvComplaintResolved, UserID: target, ActorID: adminID, LotID: lotID, ByAdmin: true, Details: ev,
	}); err != nil {
		return res, err
	}

	label := model.ComplaintTypeLabel(typ)
	verdict := "отклонена"
	if d.Accept {
		verdict = "принята"
	}
	notes := []NewNotification{
		{UserID: author, Type: model.NoteComplaintResult, Title: "Ваша жалоба " + verdict,
			Body: fmt.Sprintf("«%s» по лоту «%s». Комментарий администратора: %s", label, title, d.Comment),
			LotID: lotID, ComplaintID: id},
		{UserID: target, Type: model.NoteComplaintResult, Title: "Жалоба на вас " + verdict,
			Body: fmt.Sprintf("«%s» по лоту «%s». Комментарий администратора: %s", label, title, d.Comment),
			LotID: lotID, ComplaintID: id},
	}
	for _, n := range notes {
		note, err := notify(ctx, tx, n)
		if err != nil {
			return res, err
		}
		res.Out.addNote(note)
	}
	c, err := scanComplaint(tx.QueryRowContext(ctx, complaintSelect+` WHERE c.id = $1`, id))
	if err != nil {
		return res, mapErr(err)
	}
	if err := complaintEvidence(ctx, tx, &c); err != nil {
		return res, err
	}
	c.Mine = true
	res.Complaint = c
	return res, tx.Commit()
}

// freezeOrExtend замораживает пользователя, а если он уже заморожен (например, только что автоматически
// из-за рейтинга), назначает срок заморозки.
func freezeOrExtend(ctx context.Context, tx *sql.Tx, adminID, userID int64, reason string, until time.Time, extra map[string]any) (Outcome, error) {
	var out Outcome
	var frozen bool
	if err := tx.QueryRowContext(ctx, `SELECT `+frozenNowSQL+` FROM users u WHERE id = $1 FOR UPDATE`, userID).Scan(&frozen); err != nil {
		return out, mapErr(err)
	}
	if !frozen {
		return freezeUser(ctx, tx, adminID, userID, reason, until, extra)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE users SET frozen_until = $2, frozen_reason = $3, frozen_by = $4, frozen_auto = false WHERE id = $1`,
		userID, nullTime(until), reason, adminID); err != nil {
		return out, mapErr(err)
	}
	d := map[string]any{"until": nil, "reason": reason}
	if !until.IsZero() {
		d["until"] = ms(until)
	}
	for k, v := range extra {
		d[k] = v
	}
	if err := insertEvent(ctx, tx, EventInput{
		Type: model.EvUserFreezeTerm, UserID: userID, ActorID: adminID, ByAdmin: true, Details: d,
	}); err != nil {
		return out, err
	}
	note, err := notify(ctx, tx, NewNotification{
		UserID: userID, Type: model.NoteAccountFrozen, Title: "Срок заморозки назначен", Body: freezeBody(reason, until),
	})
	if err != nil {
		return out, err
	}
	out.addNote(note)
	return out, nil
}
