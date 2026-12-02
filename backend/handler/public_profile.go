package handler

import (
	"net/http"
)

// PublicProfile возвращает страницу профиля, доступную без сессии.
func (h *Handler) PublicProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Пользователь не найден")
		return
	}
	profile, err := h.q.GetPublicProfile(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, profile)
}
