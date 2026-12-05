package handler

import (
	"auction/logging"
	"auction/model"
	"context"
	"net/http"
	"time"

	"go.uber.org/zap"
)

// Уведомления пользователя: список, счётчик непрочитанных, отметка «прочитано» и настройки.
// Новые уведомления приходят по WebSocket (событие notification), см. live/notify.go.

// Notifications — GET /api/notifications?limit=&offset=: свежие сверху, плюс число непрочитанных.
func (h *Handler) Notifications(w http.ResponseWriter, r *http.Request, uid int64) {
	qs := r.URL.Query()
	page, err := h.q.ListNotifications(r.Context(), uid, atoi(qs.Get("limit")), atoi(qs.Get("offset")))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// NotificationsUnread — GET /api/notifications/unread: счётчик для колокольчика.
func (h *Handler) NotificationsUnread(w http.ResponseWriter, r *http.Request, uid int64) {
	n, err := h.q.UnreadNotifications(r.Context(), uid)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"unread": n})
}

// NotificationRead — POST /api/notifications/{id}/read.
func (h *Handler) NotificationRead(w http.ResponseWriter, r *http.Request, uid int64) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный id")
		return
	}
	unread, err := h.q.MarkNotificationRead(r.Context(), uid, id)
	if err != nil {
		fail(w, r, err)
		return
	}
	h.hub.NotificationsRead(uid, id, 0, unread)
	writeJSON(w, http.StatusOK, map[string]int{"unread": unread})
}

type readAllReq struct {
	LotID int64 `json:"lotId"` // 0 — все уведомления
}

// NotificationsReadAll — POST /api/notifications/read-all, тело необязательно: {"lotId": 12} —
// прочитать только уведомления по лоту (страница лота открыта, ставки и так видны).
func (h *Handler) NotificationsReadAll(w http.ResponseWriter, r *http.Request, uid int64) {
	var req readAllReq
	if !decodeOptional(w, r, &req) {
		return
	}
	if req.LotID < 0 {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный lotId")
		return
	}
	unread, changed, err := h.q.MarkAllNotificationsRead(r.Context(), uid, req.LotID)
	if err != nil {
		fail(w, r, err)
		return
	}
	if changed {
		h.hub.NotificationsRead(uid, 0, req.LotID, unread)
	}
	writeJSON(w, http.StatusOK, map[string]int{"unread": unread})
}

type notificationSettingsReq struct {
	Disabled []string `json:"disabled"`
}

func (h *Handler) notificationSettings(w http.ResponseWriter, r *http.Request, off []string) {
	writeJSON(w, http.StatusOK, map[string]any{"types": model.NotificationTypes, "disabled": off})
}

// NotificationSettings — GET /api/notifications/settings: все типы и отключённые пользователем.
func (h *Handler) NotificationSettings(w http.ResponseWriter, r *http.Request, uid int64) {
	off, err := h.q.NotificationsOff(r.Context(), uid)
	if err != nil {
		fail(w, r, err)
		return
	}
	h.notificationSettings(w, r, off)
}

// SetNotificationSettings — PUT /api/notifications/settings {"disabled": ["outbid", …]}.
// Обязательные типы (заморозка аккаунта) отключить нельзя — они молча отбрасываются.
func (h *Handler) SetNotificationSettings(w http.ResponseWriter, r *http.Request, uid int64) {
	var req notificationSettingsReq
	if !decode(w, r, &req) {
		return
	}
	if len(req.Disabled) > len(model.NotificationTypes) {
		writeError(w, http.StatusBadRequest, "validation", "Слишком много типов")
		return
	}
	off, err := h.q.SetNotificationsOff(r.Context(), uid, req.Disabled)
	if err != nil {
		fail(w, r, err)
		return
	}
	h.notificationSettings(w, r, off)
}

func setupNotificationRoutes(mux *http.ServeMux, h *Handler) {
	mux.HandleFunc("GET /api/notifications", h.authed(h.Notifications))
	mux.HandleFunc("GET /api/notifications/unread", h.authed(h.NotificationsUnread))
	mux.HandleFunc("POST /api/notifications/read-all", h.authed(h.NotificationsReadAll))
	mux.HandleFunc("POST /api/notifications/{id}/read", h.authed(h.NotificationRead))
	mux.HandleFunc("GET /api/notifications/settings", h.authed(h.NotificationSettings))
	mux.HandleFunc("PUT /api/notifications/settings", h.authed(h.SetNotificationSettings))
}

const notificationCleanupEvery = time.Hour

// StartNotificationCleanup раз в час удаляет старые уведомления: прочитанные старше
// model.NotificationReadTTLDays суток и любые старше model.NotificationMaxTTLDays.
// Работает до отмены ctx. Вызывать один раз при старте.
func (h *Handler) StartNotificationCleanup(ctx context.Context) {
	lg := h.logger().With(zap.String("component", logging.ComponentHandler))
	go func() {
		t := time.NewTicker(notificationCleanupEvery)
		defer t.Stop()
		for {
			cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			n, err := h.q.DeleteOldNotifications(cctx)
			cancel()
			switch {
			case err != nil && ctx.Err() == nil:
				lg.Error("old notifications cleanup failed", zap.Error(err))
			case n > 0:
				lg.Info("old notifications deleted", zap.Int64("count", n))
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}
