package handler

import (
	"auction/logging"
	"auction/model"
	"context"
	"net/http"
	"strconv"
	"time"

	"go.uber.org/zap"
)

// Рейтинг, сделки и заморозка со сроком.

const ratingPageSize = 20

// MyRating — GET /api/me/rating?limit=&offset=: рейтинг, правила начисления и история изменений.
func (h *Handler) MyRating(w http.ResponseWriter, r *http.Request, uid int64) {
	h.respondRating(w, r, uid)
}

func (h *Handler) respondRating(w http.ResponseWriter, r *http.Request, uid int64) {
	s, err := h.settings(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	qs := r.URL.Query()
	limit, offset := atoi(qs.Get("limit")), atoi(qs.Get("offset"))
	if limit <= 0 || limit > 100 {
		limit = ratingPageSize
	}
	if offset < 0 {
		offset = 0
	}
	info, err := h.q.RatingInfo(r.Context(), uid, s, limit, offset)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

// ConfirmDeal — POST /api/lots/{id}/deal/confirm: продавец или победитель подтверждает, что сделка состоялась.
func (h *Handler) ConfirmDeal(w http.ResponseWriter, r *http.Request, uid int64) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный id")
		return
	}
	s, err := h.settings(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	state, out, err := h.q.ConfirmDeal(r.Context(), uid, id, s)
	if err != nil {
		fail(w, r, err)
		return
	}
	h.hub.Dispatch(r.Context(), out)
	writeJSON(w, http.StatusOK, state)
}

/* ---------- администратор ---------- */

// AdminUserRating — GET /api/admin/users/{id}/rating: то же, что видит пользователь.
func (h *Handler) AdminUserRating(w http.ResponseWriter, r *http.Request, _ int64) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный id")
		return
	}
	h.respondRating(w, r, id)
}

type adjustRatingReq struct {
	Delta  int    `json:"delta"`
	Reason string `json:"reason"`
}

// AdminAdjustRating — POST /api/admin/users/{id}/rating {delta, reason}: ручное изменение с причиной.
func (h *Handler) AdminAdjustRating(w http.ResponseWriter, r *http.Request, adminID int64) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный id")
		return
	}
	var req adjustRatingReq
	if !decode(w, r, &req) {
		return
	}
	if req.Delta == 0 || req.Delta < -model.MaxSettingRating || req.Delta > model.MaxSettingRating {
		writeError(w, http.StatusBadRequest, "validation", "Изменение рейтинга: от −1000 до 1000, не ноль")
		return
	}
	reason, ok := readReason(w, req.Reason, true)
	if !ok {
		return
	}
	s, err := h.settings(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.q.AdjustRating(r.Context(), adminID, id, req.Delta, reason, s)
	if err != nil {
		fail(w, r, err)
		return
	}
	h.hub.Dispatch(r.Context(), out)
	h.respondUser(w, r, id)
}

// maxFreezeDays — самый долгий срок заморозки, который можно назначить (дальше — бессрочно).
const maxFreezeDays = 3650

// freezeUntil разбирает срок заморозки: until (мс Unix) или days (целых суток от текущего момента).
// Ничего не задано — бессрочно (нулевое время).
func freezeUntil(w http.ResponseWriter, until *int64, days *int) (time.Time, bool) {
	switch {
	case until != nil && days != nil:
		writeError(w, http.StatusBadRequest, "validation", "Укажите либо until, либо days")
		return time.Time{}, false
	case days != nil:
		if *days < 1 || *days > maxFreezeDays {
			writeError(w, http.StatusBadRequest, "validation", "Срок заморозки: от 1 до "+strconv.Itoa(maxFreezeDays)+" дней")
			return time.Time{}, false
		}
		return time.Now().Add(time.Duration(*days) * 24 * time.Hour), true
	case until != nil:
		t := time.UnixMilli(*until)
		if !t.After(time.Now()) || t.After(time.Now().AddDate(0, 0, maxFreezeDays)) {
			writeError(w, http.StatusBadRequest, "validation", "Окончание заморозки — в будущем, не дальше чем через 10 лет")
			return time.Time{}, false
		}
		return t, true
	}
	return time.Time{}, true
}

type freezeTermReq struct {
	Until *int64 `json:"until"` // мс Unix
	Days  *int   `json:"days"`
}

// AdminFreezeTerm — PUT /api/admin/users/{id}/freeze-term {until? | days?}: назначить срок заморозки
// (пустое тело или оба поля null — бессрочно).
func (h *Handler) AdminFreezeTerm(w http.ResponseWriter, r *http.Request, adminID int64) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный id")
		return
	}
	var req freezeTermReq
	if !decodeOptional(w, r, &req) {
		return
	}
	until, ok := freezeUntil(w, req.Until, req.Days)
	if !ok {
		return
	}
	out, err := h.q.SetFreezeTerm(r.Context(), adminID, id, until)
	if err != nil {
		fail(w, r, err)
		return
	}
	h.hub.Dispatch(r.Context(), out)
	h.respondUser(w, r, id)
}

/* ---------- фоновые задачи ---------- */

const maintenanceEvery = time.Minute

// StartMaintenance раз в минуту снимает заморозки с вышедшим сроком и засчитывает сделки, по которым
// вторая сторона молчит дольше model.DealAutoConfirmDays. Работает до отмены ctx.
func (h *Handler) StartMaintenance(ctx context.Context) {
	lg := h.logger().With(zap.String("component", logging.ComponentHandler))
	tick := func() {
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		out, err := h.q.UnfreezeExpired(cctx)
		h.hub.Dispatch(cctx, out)
		if err != nil && ctx.Err() == nil {
			lg.Error("failed to lift expired freezes", zap.Error(err))
		}
		s, err := h.settings(cctx)
		if err != nil {
			if ctx.Err() == nil {
				lg.Error("failed to load settings", zap.Error(err))
			}
			return
		}
		out, err = h.q.AutoConfirmDeals(cctx, s)
		h.hub.Dispatch(cctx, out)
		if err != nil && ctx.Err() == nil {
			lg.Error("failed to auto-confirm deals", zap.Error(err))
		}
	}
	go func() {
		t := time.NewTicker(maintenanceEvery)
		defer t.Stop()
		for {
			tick()
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}
