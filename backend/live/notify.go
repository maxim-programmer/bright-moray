package live

import (
	"auction/db"
	"auction/model"
	"context"

	"go.uber.org/zap"
)

// Уведомления пользователя. Сервер присылает их сам во все открытые вкладки получателя:
//
//	{"type":"notification","notification":{…},"unread":3}   новое уведомление или обновлённая группа
//	{"type":"notifications_read","id":17,"unread":2}         прочитано на другой вкладке
//	{"type":"notifications_read","id":0,"lot":12,"unread":1} прочитаны все по лоту 12 (lot = 0 — вообще все)
//
// Если у пользователя нет открытых соединений, уведомление просто ждёт его в БД.

type notificationEvent struct {
	Type         string             `json:"type"` // "notification"
	Notification model.Notification `json:"notification"`
	Unread       *int               `json:"unread,omitempty"` // null — не удалось посчитать
}

// Поле лота называется lot, а не lotId: сообщения с lotId клиент разбирает как события торгов.
type notificationsReadEvent struct {
	Type   string `json:"type"` // "notifications_read"
	ID     int64  `json:"id"`   // 0 — прочитаны все (по лоту Lot, если он задан)
	Lot    int64  `json:"lot,omitempty"`
	Unread int    `json:"unread"`
}

// Notify рассылает уже записанные уведомления их получателям.
func (h *Hub) Notify(ctx context.Context, notes ...model.Notification) {
	if len(notes) == 0 {
		return
	}
	bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), dbTimeout)
	defer cancel()
	for _, n := range notes {
		targets := h.userTargets(n.UserID, nil)
		if len(targets) == 0 {
			continue
		}
		ev := notificationEvent{Type: "notification", Notification: n}
		if c, err := h.store.UnreadNotifications(bg, n.UserID); err == nil {
			ev.Unread = &c
		} else {
			h.logger(ctx).Error("failed to count unread notifications", zap.Int64("user_id", n.UserID), zap.Error(err))
		}
		h.deliver(targets, ev)
	}
}

// NotificationsRead сообщает всем вкладкам пользователя, что уведомление id прочитано
// (id = 0 — все уведомления, а при lotID > 0 — все по этому лоту).
func (h *Hub) NotificationsRead(uid, id, lotID int64, unread int) {
	h.deliver(h.userTargets(uid, nil), notificationsReadEvent{Type: "notifications_read", ID: id, Lot: lotID, Unread: unread})
}

// Dispatch рассылает всё, что накопила операция слоя данных: системные сообщения чата и уведомления.
func (h *Hub) Dispatch(ctx context.Context, out db.Outcome) {
	for _, c := range out.Chats {
		h.ChatNotify(ctx, c)
	}
	h.Notify(ctx, out.Notes...)
}
