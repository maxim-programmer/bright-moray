package db

import (
	"auction/model"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Внутренний чат: диалоги, сообщения, статус «прочитано», блокировка собеседника.
//
// Один диалог на пару пользователей (chat_dialogs.user_lo < user_hi). У каждого участника своя
// строка chat_participants: до какого сообщения он прочитал и заблокировал ли он собеседника.
// Сообщение, отправленное пользователем, — единственный путь через SendChatMessage: там
// проверяются бан, заморозка и блокировки. Системные сообщения (sender_id = NULL) создаются
// внутри транзакций аукциона через insertChatMessage.

// chatDB — то, что нужно запросам чата и от *sql.DB, и от *sql.Tx.
type chatDB interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// ChatSent — сообщение, только что записанное в диалог, и оба его участника (для рассылки по WebSocket).
type ChatSent struct {
	Message model.ChatMessage
	Users   [2]int64
}

// ChatReadResult — итог отметки «прочитано».
type ChatReadResult struct {
	DialogID     int64
	PeerID       int64
	ReadID       int64 // до какого сообщения теперь прочитано
	Changed      bool  // false — всё уже было прочитано
	DialogUnread int   // непрочитанных в этом диалоге после отметки
	Unread       int   // непрочитанных во всех диалогах
}

func orderedPair(a, b int64) (lo, hi int64) {
	if a < b {
		return a, b
	}
	return b, a
}

// ensureDialog возвращает id диалога пары, создавая его (и строки участников) при необходимости.
func ensureDialog(ctx context.Context, ex chatDB, a, b int64) (int64, error) {
	lo, hi := orderedPair(a, b)
	var id int64
	err := ex.QueryRowContext(ctx, `SELECT id FROM chat_dialogs WHERE user_lo = $1 AND user_hi = $2`, lo, hi).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, mapErr(err)
	}
	err = ex.QueryRowContext(ctx,
		`INSERT INTO chat_dialogs (user_lo, user_hi) VALUES ($1, $2)
		 ON CONFLICT (user_lo, user_hi) DO NOTHING RETURNING id`, lo, hi).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) { // параллельный запрос создал диалог раньше
		err = ex.QueryRowContext(ctx, `SELECT id FROM chat_dialogs WHERE user_lo = $1 AND user_hi = $2`, lo, hi).Scan(&id)
	}
	if err != nil {
		return 0, mapErr(err)
	}
	if _, err := ex.ExecContext(ctx,
		`INSERT INTO chat_participants (dialog_id, user_id) VALUES ($1, $2), ($1, $3) ON CONFLICT DO NOTHING`,
		id, lo, hi); err != nil {
		return 0, mapErr(err)
	}
	return id, nil
}

// insertChatMessage записывает сообщение и обновляет «последнее сообщение» диалога.
// sender = 0 — системное сообщение. У автора сообщение сразу считается прочитанным.
func insertChatMessage(ctx context.Context, ex chatDB, dialogID, sender int64, kind, body string, lotID int64) (model.ChatMessage, error) {
	m := model.ChatMessage{DialogID: dialogID, Kind: kind, Body: body}
	var senderArg any
	if sender > 0 {
		senderArg = sender
		m.SenderID = &sender
	}
	if lotID > 0 {
		v := lotID
		m.LotID = &v
	}
	var created time.Time
	err := ex.QueryRowContext(ctx,
		`INSERT INTO chat_messages (dialog_id, sender_id, kind, body, lot_id) VALUES ($1, $2, $3, $4, $5)
		 RETURNING id, created_at`,
		dialogID, senderArg, kind, body, nullID(lotID)).Scan(&m.ID, &created)
	if err != nil {
		return m, mapErr(err)
	}
	m.CreatedAt = ms(created)
	if _, err := ex.ExecContext(ctx,
		`UPDATE chat_dialogs SET last_message_id = GREATEST(COALESCE(last_message_id, 0), $2),
		                         last_message_at = GREATEST(last_message_at, $3)
		 WHERE id = $1`, dialogID, m.ID, created); err != nil {
		return m, mapErr(err)
	}
	if sender > 0 {
		if _, err := ex.ExecContext(ctx,
			`UPDATE chat_participants SET last_read_id = GREATEST(last_read_id, $3)
			 WHERE dialog_id = $1 AND user_id = $2`, dialogID, sender, m.ID); err != nil {
			return m, mapErr(err)
		}
	}
	return m, nil
}

/* ---------- чтение ---------- */

const chatMessageCols = `m.id, m.dialog_id, m.sender_id, m.kind, m.body, m.lot_id, m.created_at`

func scanChatMessage(row interface{ Scan(...any) error }) (model.ChatMessage, error) {
	var m model.ChatMessage
	var sender, lot sql.NullInt64
	var created time.Time
	if err := row.Scan(&m.ID, &m.DialogID, &sender, &m.Kind, &m.Body, &lot, &created); err != nil {
		return m, err
	}
	if sender.Valid {
		v := sender.Int64
		m.SenderID = &v
	}
	if lot.Valid {
		v := lot.Int64
		m.LotID = &v
	}
	m.CreatedAt = ms(created)
	return m, nil
}

// chatDialogSelect — диалог глазами пользователя p.user_id ($1): собеседник, последнее сообщение,
// непрочитанные, состояние «прочитано» и блокировки обеих сторон.
const chatDialogSelect = `
SELECT d.id, d.created_at, d.last_message_at,
       p.last_read_id, p.blocked_at IS NOT NULL,
       o.last_read_id, o.blocked_at IS NOT NULL,
       u.id, u.username, u.name,
       m.id, m.sender_id, m.kind, m.body, m.lot_id, m.created_at,
       (SELECT COUNT(*) FROM chat_messages x
         WHERE x.dialog_id = d.id AND x.id > p.last_read_id AND x.sender_id IS DISTINCT FROM p.user_id)
FROM chat_participants p
JOIN chat_dialogs d       ON d.id = p.dialog_id
JOIN chat_participants o  ON o.dialog_id = d.id AND o.user_id <> p.user_id
JOIN users u              ON u.id = o.user_id
LEFT JOIN chat_messages m ON m.id = d.last_message_id
`

func scanChatDialog(row interface{ Scan(...any) error }) (model.ChatDialog, error) {
	var d model.ChatDialog
	var created, updated time.Time
	var mID, mSender, mLot sql.NullInt64
	var mKind, mBody sql.NullString
	var mCreated sql.NullTime
	err := row.Scan(&d.ID, &created, &updated,
		&d.MyReadID, &d.BlockedByMe, &d.PeerReadID, &d.BlockedMe,
		&d.Peer.ID, &d.Peer.Username, &d.Peer.Name,
		&mID, &mSender, &mKind, &mBody, &mLot, &mCreated, &d.Unread)
	if err != nil {
		return d, err
	}
	d.CreatedAt, d.UpdatedAt = ms(created), ms(updated)
	if mID.Valid {
		m := model.ChatMessage{ID: mID.Int64, DialogID: d.ID, Kind: mKind.String, Body: mBody.String, CreatedAt: ms(mCreated.Time)}
		if mSender.Valid {
			v := mSender.Int64
			m.SenderID = &v
		}
		if mLot.Valid {
			v := mLot.Int64
			m.LotID = &v
		}
		d.LastMessage = &m
	}
	return d, nil
}

// ChatDialogs — диалоги пользователя с сообщениями, свежие сверху.
func (q *Queries) ChatDialogs(ctx context.Context, uid int64) ([]model.ChatDialog, error) {
	rows, err := q.db.QueryContext(ctx, chatDialogSelect+`
		WHERE p.user_id = $1 AND d.last_message_id IS NOT NULL
		ORDER BY d.last_message_at DESC, d.id DESC LIMIT $2`, uid, model.ChatDialogsMax)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.ChatDialog{}
	for rows.Next() {
		d, err := scanChatDialog(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ChatDialog — один диалог глазами пользователя. ErrNotFound — диалога нет или пользователь в нём не участвует.
func (q *Queries) ChatDialog(ctx context.Context, uid, dialogID int64) (model.ChatDialog, error) {
	return chatDialogFor(ctx, q.db, uid, dialogID)
}

func chatDialogFor(ctx context.Context, ex chatDB, uid, dialogID int64) (model.ChatDialog, error) {
	d, err := scanChatDialog(ex.QueryRowContext(ctx, chatDialogSelect+`WHERE p.user_id = $1 AND d.id = $2`, uid, dialogID))
	return d, mapErr(err)
}

// ChatUnread — число непрочитанных сообщений во всех диалогах пользователя.
func (q *Queries) ChatUnread(ctx context.Context, uid int64) (int, error) {
	return chatUnread(ctx, q.db, uid)
}

func chatUnread(ctx context.Context, ex chatDB, uid int64) (int, error) {
	var n int
	err := ex.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM chat_participants p
		JOIN chat_messages x ON x.dialog_id = p.dialog_id AND x.id > p.last_read_id AND x.sender_id IS DISTINCT FROM p.user_id
		WHERE p.user_id = $1`, uid).Scan(&n)
	return n, err
}

// ChatMessages — страница истории: сообщения с id меньше before (0 — самые свежие), от старых к новым.
func (q *Queries) ChatMessages(ctx context.Context, uid, dialogID, before int64, limit int) (model.ChatHistory, error) {
	h := model.ChatHistory{Messages: []model.ChatMessage{}}
	if limit <= 0 {
		limit = model.ChatHistoryLimit
	}
	if limit > model.ChatHistoryMax {
		limit = model.ChatHistoryMax
	}
	err := q.db.QueryRowContext(ctx, `
		SELECT p.last_read_id, o.last_read_id
		FROM chat_participants p JOIN chat_participants o ON o.dialog_id = p.dialog_id AND o.user_id <> p.user_id
		WHERE p.dialog_id = $1 AND p.user_id = $2`, dialogID, uid).Scan(&h.MyReadID, &h.PeerReadID)
	if err != nil {
		return h, mapErr(err)
	}
	rows, err := q.db.QueryContext(ctx, `SELECT `+chatMessageCols+` FROM chat_messages m
		WHERE m.dialog_id = $1 AND ($2::bigint = 0 OR m.id < $2::bigint) ORDER BY m.id DESC LIMIT $3`,
		dialogID, before, limit+1)
	if err != nil {
		return h, err
	}
	defer rows.Close()
	for rows.Next() {
		m, err := scanChatMessage(rows)
		if err != nil {
			return h, err
		}
		h.Messages = append(h.Messages, m)
	}
	if err := rows.Err(); err != nil {
		return h, err
	}
	if len(h.Messages) > limit {
		h.HasMore = true
		h.Messages = h.Messages[:limit]
	}
	for i, j := 0, len(h.Messages)-1; i < j; i, j = i+1, j-1 { // новые сверху → от старых к новым
		h.Messages[i], h.Messages[j] = h.Messages[j], h.Messages[i]
	}
	return h, nil
}

// SearchChatUsers ищет по имени и никнейму среди жильцов общежития пользователя (без него самого и заблокированных).
// Пустой запрос — первые по алфавиту. Если общежитие у пользователя не выбрано, результат пуст.
func (q *Queries) SearchChatUsers(ctx context.Context, uid int64, query string) ([]model.ChatUser, error) {
	query = strings.TrimSpace(query)
	pat := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(query) + "%"
	rows, err := q.db.QueryContext(ctx, `
		SELECT u.id, u.username, u.name,
		       (SELECT d.id FROM chat_dialogs d WHERE d.user_lo = LEAST(u.id, $1::bigint) AND d.user_hi = GREATEST(u.id, $1::bigint))
		FROM users u
		WHERE u.dorm_id = (SELECT dorm_id FROM users WHERE id = $1::bigint)
		  AND u.id <> $1::bigint AND u.blocked_at IS NULL
		  AND ($2::text = '' OR u.username ILIKE $3 OR u.name ILIKE $3)
		ORDER BY lower(u.name), u.id LIMIT $4`, uid, query, pat, model.ChatSearchLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.ChatUser{}
	for rows.Next() {
		var u model.ChatUser
		var dialog sql.NullInt64
		if err := rows.Scan(&u.ID, &u.Username, &u.Name, &dialog); err != nil {
			return nil, err
		}
		if dialog.Valid {
			v := dialog.Int64
			u.DialogID = &v
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// hadAuctionTogether: у пары был завершённый аукцион, где один — продавец, другой — победитель.
// Таким людям можно писать друг другу и из разных общежитий (диалог создаётся автоматически,
// а для старых лотов — по кнопке «написать»).
func hadAuctionTogether(ctx context.Context, ex chatDB, a, b int64) (bool, error) {
	var ok bool
	err := ex.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM lots l
			JOIN LATERAL (SELECT user_id FROM bids WHERE lot_id = l.id ORDER BY amount DESC, id ASC LIMIT 1) w ON true
			WHERE (l.status = 'finished' OR (l.status = 'active' AND l.ends_at <= now()))
			  AND ((l.author_id = $1 AND w.user_id = $2) OR (l.author_id = $2 AND w.user_id = $1)))`,
		a, b).Scan(&ok)
	return ok, err
}

// OpenChatDialog возвращает диалог с пользователем peerID, создавая пустой при необходимости.
// Новый диалог можно начать с жильцом своего общежития или с тем, с кем был завершённый аукцион;
// заблокированный и несуществующий пользователь — ErrNotFound. Существующий диалог отдаётся всегда.
func (q *Queries) OpenChatDialog(ctx context.Context, uid, peerID int64) (model.ChatDialog, error) {
	if peerID == uid {
		return model.ChatDialog{}, model.Errf(400, "validation", "Нельзя написать самому себе")
	}
	var peerBlocked bool
	var peerDorm int16
	err := q.db.QueryRowContext(ctx,
		`SELECT blocked_at IS NOT NULL, COALESCE(dorm_id, 0) FROM users WHERE id = $1`, peerID).Scan(&peerBlocked, &peerDorm)
	if err != nil {
		return model.ChatDialog{}, mapErr(err)
	}
	if peerBlocked {
		return model.ChatDialog{}, ErrNotFound
	}

	lo, hi := orderedPair(uid, peerID)
	var id int64
	err = q.db.QueryRowContext(ctx, `SELECT id FROM chat_dialogs WHERE user_lo = $1 AND user_hi = $2`, lo, hi).Scan(&id)
	switch {
	case err == nil:
		return q.ChatDialog(ctx, uid, id)
	case !errors.Is(err, sql.ErrNoRows):
		return model.ChatDialog{}, err
	}

	var frozen bool
	var myDorm int16
	if err := q.db.QueryRowContext(ctx,
		`SELECT frozen_at IS NOT NULL, COALESCE(dorm_id, 0) FROM users WHERE id = $1`, uid).Scan(&frozen, &myDorm); err != nil {
		return model.ChatDialog{}, mapErr(err)
	}
	if frozen {
		return model.ChatDialog{}, model.Errf(403, "account_frozen", "%s", model.FrozenMessage(q.frozenReason(ctx, uid)))
	}
	if myDorm == 0 || myDorm != peerDorm {
		together, err := hadAuctionTogether(ctx, q.db, uid, peerID)
		if err != nil {
			return model.ChatDialog{}, err
		}
		if !together {
			return model.ChatDialog{}, model.Errf(403, "other_dorm", "Писать можно жильцам своего общежития")
		}
	}
	id, err = ensureDialog(ctx, q.db, uid, peerID)
	if err != nil {
		return model.ChatDialog{}, err
	}
	return q.ChatDialog(ctx, uid, id)
}

func (q *Queries) frozenReason(ctx context.Context, uid int64) string {
	var reason string
	_ = q.db.QueryRowContext(ctx, `SELECT COALESCE(frozen_reason, '') FROM users WHERE id = $1`, uid).Scan(&reason)
	return reason
}

/* ---------- запись ---------- */

// SendChatMessage — единственный путь, которым пользователь пишет в диалог. В одной транзакции проверяет,
// что отправитель — участник диалога, не заблокирован и не заморожен, что никто из пары не заблокировал
// другого, а адресат не забанен; затем записывает сообщение. Текст уже должен быть нормализован
// (model.NormalizeChatBody). ErrNotFound — диалога нет или отправитель в нём не участвует.
func (q *Queries) SendChatMessage(ctx context.Context, senderID, dialogID int64, body string) (ChatSent, error) {
	var out ChatSent
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx,
		`SELECT user_id, blocked_at IS NOT NULL FROM chat_participants WHERE dialog_id = $1 ORDER BY user_id`, dialogID)
	if err != nil {
		return out, err
	}
	var n int
	var peerID int64
	var iBlocked, peerBlockedMe, member bool
	for rows.Next() {
		var id int64
		var blocked bool
		if err := rows.Scan(&id, &blocked); err != nil {
			rows.Close()
			return out, err
		}
		if n < 2 {
			out.Users[n] = id
		}
		n++
		if id == senderID {
			member, iBlocked = true, blocked
		} else {
			peerID, peerBlockedMe = id, blocked
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	if !member || n != 2 {
		return out, ErrNotFound
	}

	var blockedAt, frozenAt sql.NullTime
	var blockedReason, frozenReason string
	if err := tx.QueryRowContext(ctx, `
		SELECT blocked_at, COALESCE(blocked_reason, ''), frozen_at, COALESCE(frozen_reason, '')
		FROM users WHERE id = $1`, senderID).Scan(&blockedAt, &blockedReason, &frozenAt, &frozenReason); err != nil {
		return out, mapErr(err)
	}
	var peerBanned bool
	if err := tx.QueryRowContext(ctx, `SELECT blocked_at IS NOT NULL FROM users WHERE id = $1`, peerID).Scan(&peerBanned); err != nil {
		return out, mapErr(err)
	}
	switch {
	case blockedAt.Valid:
		return out, model.Errf(403, "account_blocked", "%s", model.BlockedMessage(blockedReason))
	case frozenAt.Valid:
		return out, model.Errf(403, "account_frozen", "%s", model.FrozenMessage(frozenReason))
	case iBlocked:
		return out, model.Errf(403, "you_blocked_peer", "Вы заблокировали этого пользователя. Разблокируйте его, чтобы писать")
	case peerBlockedMe:
		return out, model.Errf(403, "blocked_by_peer", "Пользователь ограничил переписку с вами")
	case peerBanned:
		return out, model.Errf(403, "recipient_unavailable", "Пользователь недоступен")
	}

	msg, err := insertChatMessage(ctx, tx, dialogID, senderID, model.ChatKindText, body, 0)
	if err != nil {
		return out, err
	}
	if err := tx.Commit(); err != nil {
		return out, err
	}
	out.Message = msg
	return out, nil
}

// MarkChatRead отмечает сообщения диалога прочитанными до upTo включительно (0 — все имеющиеся).
// Отметка только растёт: повторный вызов с меньшим upTo ничего не меняет.
func (q *Queries) MarkChatRead(ctx context.Context, uid, dialogID, upTo int64) (ChatReadResult, error) {
	res := ChatReadResult{DialogID: dialogID}
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback()

	var cur int64
	err = tx.QueryRowContext(ctx,
		`SELECT last_read_id FROM chat_participants WHERE dialog_id = $1 AND user_id = $2 FOR UPDATE`,
		dialogID, uid).Scan(&cur)
	if err != nil {
		return res, mapErr(err)
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT user_id FROM chat_participants WHERE dialog_id = $1 AND user_id <> $2`, dialogID, uid).Scan(&res.PeerID); err != nil {
		return res, mapErr(err)
	}
	var maxID int64
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(id), 0) FROM chat_messages WHERE dialog_id = $1`, dialogID).Scan(&maxID); err != nil {
		return res, err
	}
	target := maxID
	if upTo > 0 && upTo < maxID {
		target = upTo
	}
	res.ReadID = cur
	if target > cur {
		if _, err := tx.ExecContext(ctx,
			`UPDATE chat_participants SET last_read_id = $3 WHERE dialog_id = $1 AND user_id = $2`,
			dialogID, uid, target); err != nil {
			return res, mapErr(err)
		}
		res.ReadID, res.Changed = target, true
	}
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM chat_messages WHERE dialog_id = $1 AND id > $2 AND sender_id IS DISTINCT FROM $3`,
		dialogID, res.ReadID, uid).Scan(&res.DialogUnread); err != nil {
		return res, err
	}
	if res.Unread, err = chatUnread(ctx, tx, uid); err != nil {
		return res, err
	}
	return res, tx.Commit()
}

// SetChatBlocked включает или выключает блокировку собеседника в диалоге. Возвращает id собеседника.
func (q *Queries) SetChatBlocked(ctx context.Context, uid, dialogID int64, blocked bool) (int64, error) {
	r, err := q.db.ExecContext(ctx, `
		UPDATE chat_participants SET blocked_at = CASE WHEN $3 THEN COALESCE(blocked_at, now()) ELSE NULL END
		WHERE dialog_id = $1 AND user_id = $2`, dialogID, uid, blocked)
	if err != nil {
		return 0, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return 0, ErrNotFound
	}
	var peer int64
	err = q.db.QueryRowContext(ctx,
		`SELECT user_id FROM chat_participants WHERE dialog_id = $1 AND user_id <> $2`, dialogID, uid).Scan(&peer)
	return peer, mapErr(err)
}

/* ---------- диалог по итогам аукциона ---------- */

// createAuctionChat открывает диалог продавца и победителя (если его ещё нет) и кладёт в него системное
// сообщение об итогах аукциона. Вызывается внутри транзакции завершения аукциона: либо аукцион завершён
// и диалог создан, либо ничего. Если у пары уже есть диалог, сообщение добавляется в него.
// Блокировки и бан на системное сообщение не влияют: итог аукциона нужен обеим сторонам.
func createAuctionChat(ctx context.Context, ex chatDB, lotID, author, winner int64, title string, price int) (*ChatSent, error) {
	if author == winner { // сам с собой не переписываются (ставки на свой лот запрещены, это страховка от испорченных данных)
		return nil, nil
	}
	var winnerName string
	if err := ex.QueryRowContext(ctx, `SELECT name FROM users WHERE id = $1`, winner).Scan(&winnerName); err != nil {
		return nil, mapErr(err)
	}
	dialogID, err := ensureDialog(ctx, ex, author, winner)
	if err != nil {
		return nil, err
	}
	body := fmt.Sprintf("Аукцион «%s» завершён. Победитель — %s, итоговая цена — %s. Договоритесь здесь о передаче лота.",
		title, winnerName, formatRub(price))
	msg, err := insertChatMessage(ctx, ex, dialogID, 0, model.ChatKindSystem, body, lotID)
	if err != nil {
		return nil, err
	}
	lo, hi := orderedPair(author, winner)
	return &ChatSent{Message: msg, Users: [2]int64{lo, hi}}, nil
}
