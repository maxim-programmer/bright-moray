package db

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"auction/model"
)

// Редактирование лота автором.
//
// Править можно:
//   - заявку на модерации (pending) — она остаётся в очереди;
//   - отклонённый (rejected) и одобренный, но ещё не начавшийся (approved) лот — после правки он
//     снова уходит на модерацию, запланированный старт сбрасывается;
//   - идущий аукцион (active), пока на него нет ни одной ставки. Если автор по правилам модерации
//     ещё новичок (его лоты проверяет администратор), аукцион останавливается и лот возвращается
//     на модерацию — иначе после одобрения можно было бы подменить содержимое. Остальные авторы
//     правят идущий аукцион без остановки: срок пересчитывается как «начало + новая длительность».
//
// Завершённый, отменённый и снятый с публикации лоты не правятся.

// OwnLotEdit — новое состояние лота целиком (так же, как при создании).
type OwnLotEdit struct {
	Title, Description, Category, Subcategory string
	StartPrice                                int
	Params                                    model.AuctionParams
	Images                                    []model.LotImage // по порядку, первое — главное
}

// OwnEditResult — итог EditOwnLot.
type OwnEditResult struct {
	Lot         model.Lot
	Changed     bool             // false — присланное совпало с текущим, ничего не менялось
	Removed     []model.LotImage // удалённые фото: их файлы больше не нужны
	PrevStatus  string
	Resubmitted bool // лот (снова) ушёл на модерацию
	WasActive   bool // до правки шли торги
	StillActive bool // торги продолжаются: таймер завершения нужно переставить
}

// minLeftAfterEdit — сколько минимум должно остаться до конца идущего аукциона после смены длительности.
const minLeftAfterEdit = time.Minute

// EditOwnLot применяет правку автора. Проверки статуса, ставок и запись идут в одной транзакции
// под блокировкой строки лота: ставка (она тоже блокирует строку) не проскочит между проверкой и записью.
// policy — действующие правила модерации (решают, остановится ли идущий аукцион).
func (q *Queries) EditOwnLot(ctx context.Context, userID, lotID int64, e OwnLotEdit, policy ModerationPolicy) (OwnEditResult, error) {
	var res OwnEditResult
	if msg := e.Params.Validate(); msg != "" {
		return res, model.Errf(400, "validation", "%s", msg)
	}
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback()

	l, err := lockLot(ctx, tx, lotID)
	if err != nil {
		return res, err
	}
	if err := l.requireAuthor(userID, "Редактировать лот может только его автор"); err != nil {
		return res, err
	}
	res.PrevStatus = l.Status
	switch {
	case l.Hidden:
		return res, model.Errf(409, "locked", "Лот снят с публикации администратором, редактировать его нельзя")
	case l.Status == model.StatusPending || l.Status == model.StatusApproved || l.Status == model.StatusRejected:
	case l.Status == model.StatusActive && !l.Ended:
		res.WasActive = true
	default:
		return res, model.Errf(409, "locked", "Лот нельзя редактировать: аукцион уже завершён или отменён")
	}

	var cur struct {
		title, desc, cat, sub string
		price, step           int
		window, extend        int
		startsAt              sql.NullTime
		bids                  int
	}
	err = tx.QueryRowContext(ctx, `
		SELECT title, description, category_id, subcategory_id, start_price, step,
		       anti_snipe_window_sec, anti_snipe_extend_sec, starts_at,
		       (SELECT COUNT(*) FROM bids WHERE lot_id = lots.id)
		FROM lots WHERE id = $1`, lotID).
		Scan(&cur.title, &cur.desc, &cur.cat, &cur.sub, &cur.price, &cur.step,
			&cur.window, &cur.extend, &cur.startsAt, &cur.bids)
	if err != nil {
		return res, mapErr(err)
	}
	if res.WasActive && cur.bids > 0 {
		return res, model.Errf(409, "has_bids", "На лот уже сделаны ставки — редактировать его нельзя")
	}

	changes := map[string]any{}
	var sets []string
	args := []any{lotID}
	set := func(name, col string, from, to any) {
		changes[name] = map[string]any{"from": from, "to": to}
		args = append(args, to)
		sets = append(sets, col+" = $"+itoa(len(args)))
	}
	if e.Title != cur.title {
		set("title", "title", cur.title, e.Title)
	}
	if e.Description != cur.desc {
		set("description", "description", cur.desc, e.Description)
	}
	if e.Category != cur.cat {
		set("category", "category_id", cur.cat, e.Category)
	}
	if e.Subcategory != cur.sub {
		set("subcategory", "subcategory_id", cur.sub, e.Subcategory)
	}
	if e.StartPrice != cur.price {
		set("startPrice", "start_price", cur.price, e.StartPrice)
	}
	if e.Params.Step != cur.step {
		set("step", "step", cur.step, e.Params.Step)
	}
	if e.Params.AntiSnipeWindowSec != cur.window {
		set("antiSnipeWindowSec", "anti_snipe_window_sec", cur.window, e.Params.AntiSnipeWindowSec)
	}
	if e.Params.AntiSnipeExtendSec != cur.extend {
		set("antiSnipeExtendSec", "anti_snipe_extend_sec", cur.extend, e.Params.AntiSnipeExtendSec)
	}
	durChanged := e.Params.DurationSec != l.Duration
	if durChanged {
		set("durationSec", "duration_seconds", l.Duration, e.Params.DurationSec)
	}

	// Пойдёт ли лот (снова) на модерацию. Для pending — он и так в очереди.
	resubmit := false
	switch l.Status {
	case model.StatusApproved, model.StatusRejected:
		resubmit = true
	case model.StatusActive:
		// для идущего аукциона важен только признак «новичок»: правило «много лотов за час»
		// относится к созданию лотов
		var role string
		var finished int
		if err := tx.QueryRowContext(ctx, `
			SELECT u.role, (SELECT COUNT(*) FROM lots
				WHERE author_id = u.id AND hidden = false
				  AND (status = 'finished' OR (status = 'active' AND ends_at <= clock_timestamp())))
			FROM users u WHERE u.id = $1`, userID).Scan(&role, &finished); err != nil {
			return res, mapErr(err)
		}
		resubmit = role != model.RoleAdmin && policy.MinAuctions > 0 && finished < policy.MinAuctions
	}

	// новый срок идущего аукциона: «начало + новая длительность», и до него должна остаться хотя бы минута
	var newEnds time.Time
	if res.WasActive && !resubmit && durChanged {
		newEnds = cur.startsAt.Time.Add(time.Duration(e.Params.DurationSec) * time.Second)
		if !cur.startsAt.Valid || newEnds.Sub(l.Now) < minLeftAfterEdit {
			return res, model.Errf(400, "validation",
				"Аукцион уже идёт: с такой длительностью он закончится меньше чем через минуту. Увеличьте длительность")
		}
	}

	if len(sets) > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE lots SET `+strings.Join(sets, ", ")+` WHERE id = $1`, args...); err != nil {
			return res, mapErr(err)
		}
	}
	ch, err := replaceLotImages(ctx, tx, lotID, e.Images)
	if err != nil {
		return res, err
	}
	if ch.Changed {
		changes["images"] = map[string]any{"total": len(ch.Final), "added": ch.Added, "removed": len(ch.Removed)}
	}
	if len(changes) == 0 {
		tx.Rollback()
		res.StillActive = res.WasActive
		res.Lot, err = q.GetLot(ctx, userID, lotID)
		return res, err
	}
	res.Removed = ch.Removed

	switch {
	case resubmit:
		res.Resubmitted = true
		if _, err := tx.ExecContext(ctx, resubmitSQL, lotID, float64(e.Params.DurationSec)); err != nil {
			return res, mapErr(err)
		}
	case res.WasActive:
		res.StillActive = true
		if durChanged {
			if _, err := tx.ExecContext(ctx, `UPDATE lots SET ends_at = $2 WHERE id = $1`, lotID, newEnds); err != nil {
				return res, mapErr(err)
			}
		}
	case durChanged:
		// заявка ещё не начиналась: расчётный конец — от создания
		if _, err := tx.ExecContext(ctx,
			`UPDATE lots SET ends_at = created_at + make_interval(secs => $2::float8) WHERE id = $1`,
			lotID, float64(e.Params.DurationSec)); err != nil {
			return res, mapErr(err)
		}
	}

	status := l.Status
	if res.Resubmitted {
		status = model.StatusPending
	}
	if err := insertEvent(ctx, tx, EventInput{
		Type: model.EvLotUpdated, UserID: userID, ActorID: userID, LotID: lotID,
		Details: map[string]any{"title": e.Title, "changes": changes, "previousStatus": l.Status, "status": status, "byAuthor": true},
	}); err != nil {
		return res, err
	}
	if err := tx.Commit(); err != nil {
		return res, err
	}
	res.Changed = true
	res.Lot, err = q.GetLot(ctx, userID, lotID)
	return res, err
}
