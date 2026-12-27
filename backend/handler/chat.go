package handler

import (
	"auction/db"
	"errors"
	"net/http"
	"strconv"
)

// Внутренний чат (REST). Сообщения в реальном времени идут по WebSocket (см. docs/API.md);
// здесь — список диалогов, история, поиск собеседника, отметка «прочитано», блокировка и тот же
// способ отправки на случай, когда сокет недоступен. Вся логика отправки — в Hub.ChatSend.

// chatFail — как fail, но «не найдено» относится к диалогу.
func chatFail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "Диалог не найден")
		return
	}
	fail(w, r, err)
}

func dialogPathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Диалог не найден")
	}
	return id, ok
}

// ChatDialogs — GET /api/chat/dialogs: диалоги с сообщениями (свежие сверху) и общее число непрочитанных.
func (h *Handler) ChatDialogs(w http.ResponseWriter, r *http.Request, uid int64) {
	dialogs, err := h.q.ChatDialogs(r.Context(), uid)
	if err != nil {
		fail(w, r, err)
		return
	}
	unread, err := h.q.ChatUnread(r.Context(), uid)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"dialogs": dialogs, "unread": unread})
}

// ChatUnread — GET /api/chat/unread: счётчик для плавающей кнопки.
func (h *Handler) ChatUnread(w http.ResponseWriter, r *http.Request, uid int64) {
	unread, err := h.q.ChatUnread(r.Context(), uid)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"unread": unread})
}

// ChatSearchUsers — GET /api/chat/users?q=: поиск пользователей для нового диалога.
func (h *Handler) ChatSearchUsers(w http.ResponseWriter, r *http.Request, uid int64) {
	if !h.chatSearchRate.allow(strconv.FormatInt(uid, 10)) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "Слишком много запросов. Подождите немного")
		return
	}
	q := r.URL.Query().Get("q")
	if len([]rune(q)) > 100 {
		writeError(w, http.StatusBadRequest, "validation", "Запрос не длиннее 100 символов")
		return
	}
	users, err := h.q.SearchChatUsers(r.Context(), uid, q)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

type openDialogReq struct {
	UserID int64 `json:"userId"`
}

// ChatOpenDialog — POST /api/chat/dialogs {userId}: открыть (при необходимости создать) диалог с пользователем.
func (h *Handler) ChatOpenDialog(w http.ResponseWriter, r *http.Request, uid int64) {
	var req openDialogReq
	if !decode(w, r, &req) {
		return
	}
	if req.UserID <= 0 {
		writeError(w, http.StatusBadRequest, "validation", "Укажите userId")
		return
	}
	if !h.chatOpenRate.allow(strconv.FormatInt(uid, 10)) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "Слишком много новых диалогов. Подождите немного")
		return
	}
	d, err := h.q.OpenChatDialog(r.Context(), uid, req.UserID)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "Пользователь не найден")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// ChatGetDialog — GET /api/chat/dialogs/{id}.
func (h *Handler) ChatGetDialog(w http.ResponseWriter, r *http.Request, uid int64) {
	id, ok := dialogPathID(w, r)
	if !ok {
		return
	}
	d, err := h.q.ChatDialog(r.Context(), uid, id)
	if err != nil {
		chatFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// ChatMessages — GET /api/chat/dialogs/{id}/messages?before=&limit=: страница истории.
func (h *Handler) ChatMessages(w http.ResponseWriter, r *http.Request, uid int64) {
	id, ok := dialogPathID(w, r)
	if !ok {
		return
	}
	qs := r.URL.Query()
	var before int64
	var limit int
	if v := qs.Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "validation", "before: id сообщения")
			return
		}
		before = n
	}
	if v := qs.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "validation", "limit: положительное число")
			return
		}
		limit = n
	}
	hist, err := h.q.ChatMessages(r.Context(), uid, id, before, limit)
	if err != nil {
		chatFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, hist)
}

type sendMessageReq struct {
	Body string `json:"body"`
}

// ChatSend — POST /api/chat/dialogs/{id}/messages {body}: то же, что chat_send по WebSocket.
func (h *Handler) ChatSend(w http.ResponseWriter, r *http.Request, uid int64) {
	id, ok := dialogPathID(w, r)
	if !ok {
		return
	}
	var req sendMessageReq
	if !decode(w, r, &req) {
		return
	}
	msg, err := h.hub.ChatSend(r.Context(), uid, id, req.Body, nil)
	if err != nil {
		chatFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, msg)
}

type readReq struct {
	UpTo int64 `json:"upTo"`
}

// ChatRead — POST /api/chat/dialogs/{id}/read {upTo?}: прочитано до сообщения upTo (без него — весь диалог).
func (h *Handler) ChatRead(w http.ResponseWriter, r *http.Request, uid int64) {
	id, ok := dialogPathID(w, r)
	if !ok {
		return
	}
	var req readReq
	if !decodeOptional(w, r, &req) {
		return
	}
	if req.UpTo < 0 {
		writeError(w, http.StatusBadRequest, "validation", "upTo: id сообщения")
		return
	}
	res, err := h.hub.ChatRead(r.Context(), uid, id, req.UpTo, nil)
	if err != nil {
		chatFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"dialogId": id, "readId": res.ReadID, "dialogUnread": res.DialogUnread, "unread": res.Unread,
	})
}

// ChatBlock / ChatUnblock — POST / DELETE /api/users/{id}/chat-block: запретить пользователю писать мне
// (и снять запрет). Работает и до первого сообщения.
func (h *Handler) ChatBlock(w http.ResponseWriter, r *http.Request, uid int64) {
	h.setChatBlock(w, r, uid, true)
}

func (h *Handler) ChatUnblock(w http.ResponseWriter, r *http.Request, uid int64) {
	h.setChatBlock(w, r, uid, false)
}

func (h *Handler) setChatBlock(w http.ResponseWriter, r *http.Request, uid int64, blocked bool) {
	target, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Пользователь не найден")
		return
	}
	id, err := h.q.DialogWith(r.Context(), uid, target)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "Пользователь не найден")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	peer, err := h.q.SetChatBlocked(r.Context(), uid, id, blocked)
	if err != nil {
		chatFail(w, r, err)
		return
	}
	h.hub.ChatDialogChanged(r.Context(), id, uid, peer)
	d, err := h.q.ChatDialog(r.Context(), uid, id)
	if err != nil {
		chatFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func setupChatRoutes(mux *http.ServeMux, h *Handler) {
	mux.HandleFunc("GET /api/chat/dialogs", h.authed(h.ChatDialogs))
	mux.HandleFunc("POST /api/chat/dialogs", h.authed(h.ChatOpenDialog))
	mux.HandleFunc("GET /api/chat/dialogs/{id}", h.authed(h.ChatGetDialog))
	mux.HandleFunc("GET /api/chat/dialogs/{id}/messages", h.authed(h.ChatMessages))
	mux.HandleFunc("POST /api/chat/dialogs/{id}/messages", h.authed(h.ChatSend))
	mux.HandleFunc("POST /api/chat/dialogs/{id}/read", h.authed(h.ChatRead))
	mux.HandleFunc("POST /api/users/{id}/chat-block", h.authed(h.ChatBlock))
	mux.HandleFunc("DELETE /api/users/{id}/chat-block", h.authed(h.ChatUnblock))
	mux.HandleFunc("GET /api/chat/unread", h.authed(h.ChatUnread))
	mux.HandleFunc("GET /api/chat/users", h.authed(h.ChatSearchUsers))
}
