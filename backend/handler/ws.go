package handler

import "net/http"

// WS — WebSocket-эндпоинт реалтайма (GET /api/ws, протокол описан в docs/API.md).
// Сессия берётся из cookie при рукопожатии; без неё можно только следить за лотами.
// Браузерный WebSocket не умеет слать заголовки, поэтому Authorization здесь
// нужен лишь не-браузерным клиентам.
//
// Заблокированный пользователь подключается как аноним: по сокету идут личные сообщения чата,
// и пока действует access-токен, они не должны доставляться тому, кого забанили.
func (h *Handler) WS(w http.ResponseWriter, r *http.Request) {
	uid := h.userID(r)
	if uid > 0 {
		if _, blocked, err := h.q.UserAccess(r.Context(), uid); err != nil || blocked {
			uid = 0
		}
	}
	h.hub.ServeWS(w, r, uid)
}
