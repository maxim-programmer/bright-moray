package live

import (
	"auction/db"
	"auction/model"
	"auction/ws"
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"go.uber.org/zap"
)

// Чат. Сообщения идут через тот же WebSocket, что и торги: хаб знает, какие соединения
// принадлежат какому пользователю (Hub.users), и доставляет событие чата обоим участникам
// диалога — на все их открытые вкладки. История, «прочитано» и счётчики хранятся в БД;
// сокет — только транспорт, поэтому всё то же самое доступно и через REST.
//
// Порядок событий внутри диалога сохраняется так же, как у лота: запись сообщения и его
// рассылка идут под мьютексом, выбираемым по id диалога.
const (
	chatRateMax    = 15               // сообщений от одного пользователя
	chatRateWindow = 30 * time.Second // за это окно; больше — rate_limited
)

// chatLimiter — скользящее окно по пользователям (общий для всех его вкладок и для REST).
type chatLimiter struct {
	mu    sync.Mutex
	hits  map[int64][]time.Time
	swept time.Time
}

func (l *chatLimiter) allow(uid int64, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hits == nil {
		l.hits = map[int64][]time.Time{}
	}
	cut := now.Add(-chatRateWindow)
	if now.Sub(l.swept) > time.Minute { // изредка вычищаем тех, кто давно молчит
		for k, v := range l.hits {
			if len(v) == 0 || v[len(v)-1].Before(cut) {
				delete(l.hits, k)
			}
		}
		l.swept = now
	}
	h := l.hits[uid]
	i := 0
	for i < len(h) && h[i].Before(cut) {
		i++
	}
	h = h[i:]
	if len(h) >= chatRateMax {
		l.hits[uid] = h
		return false
	}
	l.hits[uid] = append(h, now)
	return true
}

/* ---------- сообщения сервер → клиент ---------- */

// chat_message — новое сообщение в диалоге (от собеседника, системное или от меня с другой вкладки).
// dialog — диалог глазами получателя (нужен, чтобы показать новый диалог в списке), unread — всего
// непрочитанных у получателя.
type chatMessageEvent struct {
	Type     string            `json:"type"` // "chat_message"
	DialogID int64             `json:"dialogId"`
	Message  model.ChatMessage `json:"message"`
	Dialog   *model.ChatDialog `json:"dialog,omitempty"`
	Unread   *int              `json:"unread,omitempty"`
	Now      int64             `json:"now"`
}

// chat_sent — ответ на chat_send: сообщение записано.
type chatSentMsg struct {
	Type     string            `json:"type"` // "chat_sent"
	ReqID    string            `json:"reqId,omitempty"`
	DialogID int64             `json:"dialogId"`
	Message  model.ChatMessage `json:"message"`
	Now      int64             `json:"now"`
}

// chat_read_ok — ответ на chat_read; chat_read — то же событие для остальных вкладок пользователя.
type chatReadMsg struct {
	Type         string `json:"type"`
	ReqID        string `json:"reqId,omitempty"`
	DialogID     int64  `json:"dialogId"`
	ReadID       int64  `json:"readId"`       // прочитано до этого сообщения включительно
	DialogUnread int    `json:"dialogUnread"` // осталось непрочитанных в диалоге
	Unread       int    `json:"unread"`       // осталось непрочитанных всего
}

// chat_peer_read — собеседник прочитал диалог до сообщения readId («прочитано» у моих сообщений).
type chatPeerReadEvent struct {
	Type     string `json:"type"` // "chat_peer_read"
	DialogID int64  `json:"dialogId"`
	UserID   int64  `json:"userId"`
	ReadID   int64  `json:"readId"`
}

// chat_dialog — диалог изменился (например, один из участников заблокировал другого).
type chatDialogEvent struct {
	Type   string           `json:"type"` // "chat_dialog"
	Dialog model.ChatDialog `json:"dialog"`
}

/* ---------- операции хаба ---------- */

func (h *Hub) chatLock(dialogID int64) *sync.Mutex {
	return &h.chatLocks[uint64(dialogID)%lockStripes]
}

// userTargets — соединения пользователя, кроме skip (соединение-инициатор получает ответ, а не событие).
func (h *Hub) userTargets(uid int64, skip *client) []*client {
	h.mu.RLock()
	defer h.mu.RUnlock()
	set := h.users[uid]
	out := make([]*client, 0, len(set))
	for c := range set {
		if c != skip {
			out = append(out, c)
		}
	}
	return out
}

// deliver кладёт сообщение в очереди клиентов; тех, кто не успевает читать, отключает.
func (h *Hub) deliver(targets []*client, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		h.log.Error("failed to marshal chat event", zap.Error(err))
		return
	}
	for _, c := range targets {
		if !c.enqueue(data) {
			c.log().Warn("slow client disconnected")
			c.conn.Close()
		}
	}
}

// ChatSend записывает сообщение пользователя и рассылает его участникам диалога. Это единственный
// путь отправки — и для REST, и для WebSocket. origin — соединение-инициатор (ему событие не шлётся,
// оно получит ответ chat_sent); nil — запрос пришёл по REST.
func (h *Hub) ChatSend(ctx context.Context, uid, dialogID int64, body string, origin *client) (model.ChatMessage, error) {
	body, verr := model.NormalizeChatBody(body)
	if verr != nil {
		return model.ChatMessage{}, verr
	}
	if !h.chat.allow(uid, time.Now()) {
		return model.ChatMessage{}, model.Errf(429, "rate_limited", "Слишком много сообщений. Подождите немного")
	}
	mu := h.chatLock(dialogID)
	mu.Lock()
	defer mu.Unlock()

	sent, err := h.store.SendChatMessage(ctx, uid, dialogID, body)
	if err != nil {
		return model.ChatMessage{}, err
	}
	h.logger(ctx).Info("chat message sent", zap.Int64("dialog_id", dialogID), zap.Int64("message_id", sent.Message.ID))
	h.pushChatMessage(ctx, sent, origin)
	return sent.Message, nil
}

// ChatNotify рассылает уже записанное сообщение (системное — об итогах аукциона).
func (h *Hub) ChatNotify(ctx context.Context, sent db.ChatSent) {
	mu := h.chatLock(sent.Message.DialogID)
	mu.Lock()
	defer mu.Unlock()
	h.pushChatMessage(ctx, sent, nil)
}

// pushChatMessage шлёт событие chat_message каждому из двух участников, у которого есть открытые
// соединения (для остальных БД не читаем). Вызывается под мьютексом диалога, уже после записи.
func (h *Hub) pushChatMessage(ctx context.Context, sent db.ChatSent, skip *client) {
	bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), dbTimeout)
	defer cancel()
	dialogID := sent.Message.DialogID
	for _, uid := range sent.Users {
		targets := h.userTargets(uid, skip)
		if len(targets) == 0 {
			continue
		}
		ev := chatMessageEvent{Type: "chat_message", DialogID: dialogID, Message: sent.Message, Now: nowMs()}
		if d, err := h.store.ChatDialog(bg, uid, dialogID); err == nil {
			ev.Dialog = &d
		} else {
			h.logger(ctx).Error("failed to load dialog for chat event", zap.Int64("dialog_id", dialogID), zap.Error(err))
		}
		if n, err := h.store.ChatUnread(bg, uid); err == nil {
			ev.Unread = &n
		} else {
			h.logger(ctx).Error("failed to count unread for chat event", zap.Int64("user_id", uid), zap.Error(err))
		}
		h.deliver(targets, ev)
	}
}

// ChatRead отмечает диалог прочитанным до upTo (0 — весь) и сообщает об этом остальным вкладкам
// пользователя и собеседнику. origin — соединение-инициатор (nil — REST).
func (h *Hub) ChatRead(ctx context.Context, uid, dialogID, upTo int64, origin *client) (db.ChatReadResult, error) {
	mu := h.chatLock(dialogID)
	mu.Lock()
	defer mu.Unlock()

	res, err := h.store.MarkChatRead(ctx, uid, dialogID, upTo)
	if err != nil {
		return res, err
	}
	if res.Changed {
		h.deliver(h.userTargets(uid, origin), chatReadMsg{
			Type: "chat_read", DialogID: dialogID, ReadID: res.ReadID, DialogUnread: res.DialogUnread, Unread: res.Unread,
		})
		h.deliver(h.userTargets(res.PeerID, nil), chatPeerReadEvent{
			Type: "chat_peer_read", DialogID: dialogID, UserID: uid, ReadID: res.ReadID,
		})
	}
	return res, nil
}

// ChatDialogChanged сообщает участникам диалога, что он изменился (блокировка собеседника и т. п.).
func (h *Hub) ChatDialogChanged(ctx context.Context, dialogID int64, users ...int64) {
	mu := h.chatLock(dialogID)
	mu.Lock()
	defer mu.Unlock()

	bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), dbTimeout)
	defer cancel()
	for _, uid := range users {
		targets := h.userTargets(uid, nil)
		if len(targets) == 0 {
			continue
		}
		d, err := h.store.ChatDialog(bg, uid, dialogID)
		if err != nil {
			h.logger(ctx).Error("failed to load dialog for chat event", zap.Int64("dialog_id", dialogID), zap.Error(err))
			continue
		}
		h.deliver(targets, chatDialogEvent{Type: "chat_dialog", Dialog: d})
	}
}

// DisconnectUser закрывает все соединения пользователя (например, после блокировки):
// заблокированный не должен продолжать получать чужие сообщения.
func (h *Hub) DisconnectUser(uid int64) {
	for _, c := range h.userTargets(uid, nil) {
		c.closeWith(ws.ClosePolicy, "account blocked")
	}
}

// EndSessions закрывает все соединения пользователя после отзыва его сессий (смена или восстановление
// пароля, «выйти везде»). Клиенты переподключатся: со свежим токеном — как пользователь, со старым — анонимно.
func (h *Hub) EndSessions(uid int64) {
	for _, c := range h.userTargets(uid, nil) {
		c.closeWith(ws.ClosePolicy, "session revoked")
	}
}

/* ---------- обработка сообщений клиента ---------- */

func (c *client) chatFailure(err error, reqID string, dialogID int64) {
	var ae *model.APIError
	switch {
	case errors.As(err, &ae):
		c.reply(errorMsg{Type: "error", Code: ae.Code, Message: ae.Message, ReqID: reqID, DialogID: dialogID})
	case errors.Is(err, db.ErrNotFound):
		c.reply(errorMsg{Type: "error", Code: "not_found", Message: "Диалог не найден", ReqID: reqID, DialogID: dialogID})
	case errors.Is(err, context.Canceled):
		// клиент ушёл — отвечать некому
	default:
		c.log().Error("internal error", zap.Int64("dialog_id", dialogID), zap.Error(err))
		c.reply(errorMsg{Type: "error", Code: "internal", Message: "Внутренняя ошибка сервера", ReqID: reqID, DialogID: dialogID})
	}
}

// chatPrecheck: для сообщений чата нужна сессия и dialogId.
func (c *client) chatPrecheck(m clientMsg) bool {
	switch {
	case c.uid == 0:
		c.reply(errorMsg{Type: "error", Code: "unauthorized", Message: "Войдите в аккаунт", ReqID: m.ReqID, DialogID: m.DialogID})
		return false
	case m.DialogID <= 0:
		c.reply(errorMsg{Type: "error", Code: "validation", Message: "Укажите dialogId", ReqID: m.ReqID})
		return false
	}
	return true
}

func (c *client) chatSend(m clientMsg) {
	if !c.chatPrecheck(m) {
		return
	}
	ctx, cancel := context.WithTimeout(c.ctx, 2*dbTimeout)
	defer cancel()
	msg, err := c.h.ChatSend(ctx, c.uid, m.DialogID, m.Body, c)
	if err != nil {
		c.chatFailure(err, m.ReqID, m.DialogID)
		return
	}
	c.reply(chatSentMsg{Type: "chat_sent", ReqID: m.ReqID, DialogID: m.DialogID, Message: msg, Now: nowMs()})
}

func (c *client) chatRead(m clientMsg) {
	if !c.chatPrecheck(m) {
		return
	}
	ctx, cancel := context.WithTimeout(c.ctx, 2*dbTimeout)
	defer cancel()
	res, err := c.h.ChatRead(ctx, c.uid, m.DialogID, m.UpTo, c)
	if err != nil {
		c.chatFailure(err, m.ReqID, m.DialogID)
		return
	}
	c.reply(chatReadMsg{
		Type: "chat_read_ok", ReqID: m.ReqID, DialogID: m.DialogID,
		ReadID: res.ReadID, DialogUnread: res.DialogUnread, Unread: res.Unread,
	})
}
