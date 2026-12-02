package handler

import (
	"auction/db"
	"auction/model"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

// Жалобы на диалоги чата и чтение переписки администратором. Переписку админ видит только через
// жалобу, и каждое чтение записывается в журнал событий (chat.admin_read) — см. db/chat_reports.go.

func reportFail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "Жалоба не найдена")
		return
	}
	fail(w, r, err)
}

type reportReq struct {
	Reason string `json:"reason"`
}

// ChatReport — POST /api/chat/dialogs/{id}/report {reason}: пожаловаться на диалог. К жалобе
// прикрепляются последние сообщения диалога как доказательства.
func (h *Handler) ChatReport(w http.ResponseWriter, r *http.Request, uid int64) {
	id, ok := dialogPathID(w, r)
	if !ok {
		return
	}
	var req reportReq
	if !decode(w, r, &req) {
		return
	}
	reason, verr := model.NormalizeChatReason(req.Reason)
	if verr != nil {
		fail(w, r, verr)
		return
	}
	if !h.chatReportRate.allow(strconv.FormatInt(uid, 10)) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "Слишком много жалоб. Подождите немного")
		return
	}
	report, err := h.q.CreateChatReport(r.Context(), uid, id, reason)
	if err != nil {
		chatFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": report.ID, "status": report.Status, "attached": report.Attached})
}

// AdminChatReports — GET /api/admin/chat/reports?status=&userId=: список жалоб (без текста переписки).
func (h *Handler) AdminChatReports(w http.ResponseWriter, r *http.Request, _ int64) {
	qs := r.URL.Query()
	f := model.ChatReportFilter{Status: qs.Get("status")}
	switch f.Status {
	case "", model.ReportOpen, model.ReportResolved, model.ReportDismissed:
	default:
		writeError(w, http.StatusBadRequest, "validation", "status: open, resolved или dismissed")
		return
	}
	if v := strings.TrimSpace(qs.Get("userId")); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "validation", "userId: id пользователя")
			return
		}
		f.ReportedID = id
	}
	page, size, offset := adminPaging(r)
	reports, total, err := h.q.ListChatReports(r.Context(), f, size, offset)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse("reports", reports, total, page, size))
}

// AdminChatReport — GET /api/admin/chat/reports/{id}: сведения о жалобе без текста переписки.
func (h *Handler) AdminChatReport(w http.ResponseWriter, r *http.Request, _ int64) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Жалоба не найдена")
		return
	}
	report, err := h.q.GetChatReport(r.Context(), id)
	if err != nil {
		reportFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"report": report})
}

// AdminChatEvidence — GET /api/admin/chat/reports/{id}/evidence: сообщения, прикреплённые к жалобе. Пишется в журнал.
func (h *Handler) AdminChatEvidence(w http.ResponseWriter, r *http.Request, adminID int64) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Жалоба не найдена")
		return
	}
	v, err := h.q.AdminChatEvidence(r.Context(), adminID, id)
	if err != nil {
		reportFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// AdminChatDialog — GET /api/admin/chat/reports/{id}/messages?before=&limit=: переписка по нерассмотренной
// жалобе до момента её подачи. Каждая страница пишется в журнал.
func (h *Handler) AdminChatDialog(w http.ResponseWriter, r *http.Request, adminID int64) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Жалоба не найдена")
		return
	}
	qs := r.URL.Query()
	var before int64
	var limit int
	if s := qs.Get("before"); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "validation", "before: id сообщения")
			return
		}
		before = n
	}
	if s := qs.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "validation", "limit: положительное число")
			return
		}
		limit = n
	}
	v, err := h.q.AdminChatDialog(r.Context(), adminID, id, before, limit)
	if err != nil {
		reportFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

type resolveReportReq struct {
	Status     string `json:"status"`
	Resolution string `json:"resolution"`
}

// AdminResolveChatReport — POST /api/admin/chat/reports/{id}/resolve {status, resolution?}.
func (h *Handler) AdminResolveChatReport(w http.ResponseWriter, r *http.Request, adminID int64) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Жалоба не найдена")
		return
	}
	var req resolveReportReq
	if !decode(w, r, &req) {
		return
	}
	if req.Status != model.ReportResolved && req.Status != model.ReportDismissed {
		writeError(w, http.StatusBadRequest, "validation", "status: resolved (нарушение подтверждено) или dismissed (отклонена)")
		return
	}
	resolution, ok := readReason(w, req.Resolution, false)
	if !ok {
		return
	}
	report, err := h.q.ResolveChatReport(r.Context(), adminID, id, req.Status, resolution)
	if err != nil {
		reportFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"report": report})
}

func init() {
	adminRoutes = append(adminRoutes, func(mux *http.ServeMux, h *Handler) {
		a := h.adminOnly
		mux.HandleFunc("GET /api/admin/chat/reports", a(h.AdminChatReports))
		mux.HandleFunc("GET /api/admin/chat/reports/{id}", a(h.AdminChatReport))
		mux.HandleFunc("GET /api/admin/chat/reports/{id}/evidence", a(h.AdminChatEvidence))
		mux.HandleFunc("GET /api/admin/chat/reports/{id}/messages", a(h.AdminChatDialog))
		mux.HandleFunc("POST /api/admin/chat/reports/{id}/resolve", a(h.AdminResolveChatReport))
	})
}
