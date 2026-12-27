package db

import (
	"auction/model"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Сделки по итогам аукционов. Сделка появляется в транзакции завершения аукциона с победителем.
// Состоялась — обе стороны подтвердили (или одна подтвердила, а вторая за model.DealAutoConfirmDays
// не подтвердила и не пожаловалась): обеим начисляется рейтинг. Сорвана — по решению администратора
// по жалобе «не вышел на связь»: рейтинг списывается с сорвавшего. Отменена — итог аукциона аннулирован.

// lockedDeal — сделка под блокировкой строки.
type lockedDeal struct {
	LotID, Seller, Buyer int64
	Price                int
	Status               string
	SellerAt, BuyerAt    sql.NullTime
	Title                string
}

func lockDeal(ctx context.Context, tx *sql.Tx, lotID int64) (lockedDeal, error) {
	var d lockedDeal
	err := tx.QueryRowContext(ctx, `
		SELECT d.lot_id, d.seller_id, d.buyer_id, d.price, d.status, d.seller_confirmed_at, d.buyer_confirmed_at, l.title
		FROM deals d JOIN lots l ON l.id = d.lot_id
		WHERE d.lot_id = $1 FOR UPDATE OF d`, lotID).
		Scan(&d.LotID, &d.Seller, &d.Buyer, &d.Price, &d.Status, &d.SellerAt, &d.BuyerAt, &d.Title)
	return d, mapErr(err)
}

// createDeal заводит сделку при завершении аукциона (повторный вызов ничего не меняет).
func createDeal(ctx context.Context, ex chatDB, lotID, seller, buyer int64, price int) error {
	if seller == buyer {
		return nil
	}
	_, err := ex.ExecContext(ctx, `
		INSERT INTO deals (lot_id, seller_id, buyer_id, price) VALUES ($1, $2, $3, $4)
		ON CONFLICT (lot_id) DO NOTHING`, lotID, seller, buyer, price)
	return mapErr(err)
}

// ConfirmDeal — сторона подтверждает, что сделка состоялась. Когда подтвердили обе, сделка
// закрывается и обеим начисляется рейтинг. Чужая сделка или её нет — ErrNotFound.
func (q *Queries) ConfirmDeal(ctx context.Context, uid, lotID int64, s model.Settings) (model.DealState, Outcome, error) {
	var out Outcome
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return model.DealState{}, out, err
	}
	defer tx.Rollback()

	d, err := lockDeal(ctx, tx, lotID)
	if err != nil {
		return model.DealState{}, out, err
	}
	if uid != d.Seller && uid != d.Buyer {
		return model.DealState{}, out, ErrNotFound
	}
	if d.Status != model.DealPending {
		return model.DealState{}, out, model.Errf(409, "deal_closed", "Сделка уже закрыта")
	}
	mine, peerAt := &d.SellerAt, d.BuyerAt
	col, peer, who := "seller_confirmed_at", d.Buyer, "Продавец"
	if uid == d.Buyer {
		mine, peerAt = &d.BuyerAt, d.SellerAt
		col, peer, who = "buyer_confirmed_at", d.Seller, "Победитель"
	}
	if mine.Valid {
		return model.DealState{}, out, model.Errf(409, "already_confirmed", "Вы уже подтвердили сделку")
	}
	var now time.Time
	if err := tx.QueryRowContext(ctx,
		`UPDATE deals SET `+col+` = clock_timestamp() WHERE lot_id = $1 RETURNING `+col, lotID).Scan(&now); err != nil {
		return model.DealState{}, out, mapErr(err)
	}
	*mine = sql.NullTime{Time: now, Valid: true}
	if err := insertEvent(ctx, tx, EventInput{
		Type: model.EvDealConfirmed, UserID: uid, ActorID: uid, LotID: lotID,
		Details: map[string]any{"title": d.Title, "role": col[:len(col)-len("_confirmed_at")]},
	}); err != nil {
		return model.DealState{}, out, err
	}
	if peerAt.Valid {
		o, err := completeDeal(ctx, tx, d, s, false)
		if err != nil {
			return model.DealState{}, out, err
		}
		out.Merge(o)
	} else {
		note, err := notify(ctx, tx, NewNotification{
			UserID: peer, Type: model.NoteDealConfirmed, Title: who + " подтвердил сделку",
			Body: fmt.Sprintf("«%s»: подтвердите, что сделка состоялась, или подайте жалобу в профиле второй стороны, если что-то пошло не так. "+
				"Через %d дней сделка будет засчитана автоматически.", d.Title, model.DealAutoConfirmDays),
			LotID: lotID,
		})
		if err != nil {
			return model.DealState{}, out, err
		}
		out.addNote(note)
	}
	state, err := dealState(ctx, tx, lotID, uid)
	if err != nil || state == nil {
		return model.DealState{}, out, mapErr(err)
	}
	if err := tx.Commit(); err != nil {
		return model.DealState{}, Outcome{}, err
	}
	return *state, out, nil
}

// completeDeal закрывает сделку как состоявшуюся: обеим сторонам — рейтинг и уведомление.
func completeDeal(ctx context.Context, tx *sql.Tx, d lockedDeal, s model.Settings, auto bool) (Outcome, error) {
	var out Outcome
	if _, err := tx.ExecContext(ctx,
		`UPDATE deals SET status = 'completed', closed_at = clock_timestamp() WHERE lot_id = $1`, d.LotID); err != nil {
		return out, mapErr(err)
	}
	if err := insertEvent(ctx, tx, EventInput{
		Type: model.EvDealCompleted, UserID: d.Seller, LotID: d.LotID,
		Details: map[string]any{"title": d.Title, "sellerId": d.Seller, "buyerId": d.Buyer, "price": d.Price, "auto": auto},
	}); err != nil {
		return out, err
	}
	reason := fmt.Sprintf("Сделка по лоту «%s» состоялась", d.Title)
	body := fmt.Sprintf("«%s»: обе стороны подтвердили сделку.", d.Title)
	if auto {
		body = fmt.Sprintf("«%s»: сделка засчитана автоматически — вторая сторона не возразила за %d дней.", d.Title, model.DealAutoConfirmDays)
	}
	// строки пользователей блокируем по возрастанию id: параллельные сделки тех же людей не зациклятся
	users := []int64{d.Seller, d.Buyer}
	if users[0] > users[1] {
		users[0], users[1] = users[1], users[0]
	}
	for _, uid := range users {
		if s.RatingDealReward > 0 {
			o, err := changeRating(ctx, tx, s, RatingInput{
				UserID: uid, Delta: s.RatingDealReward, Kind: model.RatingDealCompleted, Reason: reason, LotID: d.LotID,
			})
			if err != nil {
				return out, err
			}
			out.Merge(o)
		}
		note, err := notify(ctx, tx, NewNotification{
			UserID: uid, Type: model.NoteDealConfirmed, Title: "Сделка состоялась", Body: body, LotID: d.LotID,
		})
		if err != nil {
			return out, err
		}
		out.addNote(note)
	}
	return out, nil
}

// failDeal закрывает сделку как сорванную по вине guilty (решение администратора по жалобе):
// с сорвавшего списывается рейтинг. failed = false — незакрытой сделки с его участием нет
// (тогда вызывающий списывает рейтинг как за обычную жалобу). delta — сколько списано.
func failDeal(ctx context.Context, tx *sql.Tx, lotID, guilty, adminID, complaintID int64, s model.Settings) (out Outcome, failed bool, delta int, err error) {
	d, err := lockDeal(ctx, tx, lotID)
	if errors.Is(err, ErrNotFound) {
		return out, false, 0, nil // сделки нет (например, лот завершился до появления сделок)
	}
	if err != nil {
		return out, false, 0, err
	}
	if d.Status != model.DealPending || (guilty != d.Seller && guilty != d.Buyer) {
		return out, false, 0, nil // уже закрыта или виноват не участник
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE deals SET status = 'failed', closed_at = clock_timestamp(), failed_user_id = $2 WHERE lot_id = $1`,
		lotID, guilty); err != nil {
		return out, false, 0, mapErr(err)
	}
	if err := insertEvent(ctx, tx, EventInput{
		Type: model.EvDealFailed, UserID: guilty, ActorID: adminID, LotID: lotID, ByAdmin: adminID > 0,
		Details: map[string]any{"title": d.Title, "complaintId": complaintID},
	}); err != nil {
		return out, false, 0, err
	}
	if s.RatingDealPenalty > 0 {
		o, err := changeRating(ctx, tx, s, RatingInput{
			UserID: guilty, Delta: -s.RatingDealPenalty, Kind: model.RatingDealFailed,
			Reason: fmt.Sprintf("Сделка по лоту «%s» сорвана по вашей вине", d.Title),
			LotID:  lotID, ComplaintID: complaintID, ActorID: adminID,
		})
		if err != nil {
			return out, false, 0, err
		}
		out.Merge(o)
		delta = -s.RatingDealPenalty
	}
	return out, true, delta, nil
}

// cancelDeal отменяет незакрытую сделку (итог аукциона аннулирован).
func cancelDeal(ctx context.Context, tx *sql.Tx, lotID int64) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE deals SET status = 'cancelled', closed_at = clock_timestamp() WHERE lot_id = $1 AND status = 'pending'`, lotID)
	return mapErr(err)
}

// syncDealBuyer — после удаления спорной ставки победитель мог смениться: незакрытая сделка
// переходит к новому победителю (подтверждения сбрасываются) или отменяется, если ставок не осталось.
func syncDealBuyer(ctx context.Context, tx *sql.Tx, lotID, seller int64) error {
	buyer, price, ok, err := leaderOf(ctx, tx, lotID)
	if err != nil {
		return err
	}
	if !ok || buyer == seller {
		return cancelDeal(ctx, tx, lotID)
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO deals (lot_id, seller_id, buyer_id, price) VALUES ($1, $2, $3, $4)
		ON CONFLICT (lot_id) DO UPDATE SET buyer_id = EXCLUDED.buyer_id, price = EXCLUDED.price,
		       seller_confirmed_at = NULL, buyer_confirmed_at = NULL
		WHERE deals.status = 'pending' AND deals.buyer_id <> EXCLUDED.buyer_id`, lotID, seller, buyer, price)
	return mapErr(err)
}

// dealState — сделка по лоту глазами viewer (nil — сделки нет или viewer в ней не участвует).
func dealState(ctx context.Context, ex chatDB, lotID, viewer int64) (*model.DealState, error) {
	var seller, buyer int64
	var status string
	var sellerAt, buyerAt, closed sql.NullTime
	err := ex.QueryRowContext(ctx, `
		SELECT seller_id, buyer_id, status, seller_confirmed_at, buyer_confirmed_at, closed_at
		FROM deals WHERE lot_id = $1`, lotID).Scan(&seller, &buyer, &status, &sellerAt, &buyerAt, &closed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if viewer != seller && viewer != buyer {
		return nil, nil
	}
	st := &model.DealState{Status: status, MyConfirmed: sellerAt.Valid, PeerConfirmed: buyerAt.Valid}
	if viewer == buyer {
		st.MyConfirmed, st.PeerConfirmed = buyerAt.Valid, sellerAt.Valid
	}
	if status == model.DealPending && sellerAt.Valid != buyerAt.Valid {
		first := sellerAt.Time
		if buyerAt.Valid {
			first = buyerAt.Time
		}
		v := ms(first.Add(model.DealAutoConfirmDays * 24 * time.Hour))
		st.AutoConfirmAt = &v
	}
	if closed.Valid {
		v := ms(closed.Time)
		st.ClosedAt = &v
	}
	return st, nil
}

// autoConfirmSQL — незакрытые сделки, которые одна сторона подтвердила больше model.DealAutoConfirmDays
// суток назад, а вторая так и не ответила. Пока по лоту есть нерассмотренная жалоба, сделка ждёт решения.
const autoConfirmSQL = `
	SELECT d.lot_id FROM deals d
	WHERE d.status = 'pending'
	  AND (d.seller_confirmed_at IS NULL) <> (d.buyer_confirmed_at IS NULL)
	  AND COALESCE(d.seller_confirmed_at, d.buyer_confirmed_at) <= clock_timestamp() - make_interval(days => $1)
	  AND NOT EXISTS (SELECT 1 FROM complaints c WHERE c.lot_id = d.lot_id AND c.status = 'open')`

// AutoConfirmDeals засчитывает сделки, по которым вторая сторона молчит дольше срока.
// При ошибке возвращает то, что успело закрыться.
func (q *Queries) AutoConfirmDeals(ctx context.Context, s model.Settings) (Outcome, error) {
	var out Outcome
	rows, err := q.db.QueryContext(ctx, autoConfirmSQL+` ORDER BY d.lot_id LIMIT 200`, model.DealAutoConfirmDays)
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
		o, err := q.autoConfirmDeal(ctx, id, s)
		if err != nil {
			return out, err
		}
		out.Merge(o)
	}
	return out, nil
}

func (q *Queries) autoConfirmDeal(ctx context.Context, lotID int64, s model.Settings) (Outcome, error) {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return Outcome{}, err
	}
	defer tx.Rollback()
	d, err := lockDeal(ctx, tx, lotID)
	if err != nil {
		return Outcome{}, err
	}
	// под блокировкой перепроверяем: вторая сторона могла успеть ответить
	var due bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (`+autoConfirmSQL+` AND d.lot_id = $2)`,
		model.DealAutoConfirmDays, lotID).Scan(&due); err != nil {
		return Outcome{}, err
	}
	if !due {
		return Outcome{}, nil
	}
	out, err := completeDeal(ctx, tx, d, s, true)
	if err != nil {
		return Outcome{}, err
	}
	return out, tx.Commit()
}
