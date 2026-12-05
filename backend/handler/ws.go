package handler

import (
	"auction/logging"
	"net/http"
)

// WS — WebSocket-эндпоинт реалтайма (GET /api/ws, протокол описан в docs/API.md).
// Сессия берётся из cookie при рукопожатии; без неё можно только следить за лотами.
// Браузерный WebSocket не умеет слать заголовки, поэтому Authorization здесь
// нужен лишь не-браузерным клиентам.
//
// Заблокированный пользователь подключается как аноним: по сокету идут личные сообщения чата,
// и пока действует access-токен, они не должны доставляться тому, кого забанили. Так же — с токеном,
// выпущенным до отзыва сессий (смена или восстановление пароля, «выйти везде»).
func (h *Handler) WS(w http.ResponseWriter, r *http.Request) {
	var uid int64
	if cl, ok := h.accessClaims(r); ok {
		uid = cl.Subject
		logging.SetUser(r.Context(), uid)
		if acc, err := h.q.UserAccess(r.Context(), uid); err != nil || acc.Blocked || acc.Stale(cl.IssuedAt) {
			uid = 0
		}
	}
	h.hub.ServeWS(w, r, uid)
}
