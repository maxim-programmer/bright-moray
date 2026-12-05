package handler

import (
	"auction/db"
	"auction/model"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Жалобы на участников торгов (пользователь) и их рассмотрение (администратор).

type complaintReq struct {
	LotID       int64    `json:"lotId"`
	TargetID    int64    `json:"targetId"`
	Type        string   `json:"type"`
	Description string   `json:"description"`
	Images      []string `json:"images"`     // ссылки из POST /api/uploads
	AttachChat  bool     `json:"attachChat"` // приложить последние сообщения переписки с этим пользователем
}

// complaintImages проверяет скриншоты: только загруженные на сервер картинки, без повторов.
func (h *Handler) complaintImages(urls []string) ([]model.LotImage, string) {
	if len(urls) > model.ComplaintMaxImages {
		return nil, "Не больше " + strconv.Itoa(model.ComplaintMaxImages) + " скриншотов"
	}
	out := make([]model.LotImage, 0, len(urls))
	for _, u := range urls {
		m := uploadRe.FindStringSubmatch(u)
		if m == nil {
			return nil, "Скриншоты загружаются через сайт"
		}
		im := model.LotImage{URL: u, Thumb: uploadsURL + m[1] + thumbSuffix + ".jpg"}
		if !h.uploadExists(im.URL) || !h.uploadExists(im.Thumb) {
			return nil, "Скриншот не найден на сервере, загрузите его заново"
		}
		out = append(out, im)
	}
	if sameURLTwice(out) {
		return nil, "Один и тот же скриншот добавлен дважды"
	}
	return out, ""
}

// CreateComplaint — POST /api/complaints.
func (h *Handler) CreateComplaint(w http.ResponseWriter, r *http.Request, uid int64) {
	var req complaintReq
	if !decode(w, r, &req) {
		return
	}
	desc := strings.TrimSpace(req.Description)
	if n := utf8.RuneCountInString(desc); n < model.ComplaintDescMin || n > model.ComplaintDescMax {
		writeError(w, http.StatusBadRequest, "validation",
			"Опишите, что произошло: от "+strconv.Itoa(model.ComplaintDescMin)+" до "+strconv.Itoa(model.ComplaintDescMax)+" символов")
		return
	}
	if req.LotID <= 0 || req.TargetID <= 0 {
		writeError(w, http.StatusBadRequest, "validation", "Укажите лот и пользователя")
		return
	}
	images, msg := h.complaintImages(req.Images)
	if msg != "" {
		writeError(w, http.StatusBadRequest, "validation", msg)
		return
	}
	c, err := h.q.CreateComplaint(r.Context(), uid, db.NewComplaint{
		LotID: req.LotID, TargetID: req.TargetID, Type: req.Type, Description: desc,
		Images: images, AttachChat: req.AttachChat,
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

// MyComplaints — GET /api/complaints?page=: поданные мной и на меня.
func (h *Handler) MyComplaints(w http.ResponseWriter, r *http.Request, uid int64) {
	page, size, offset := adminPaging(r)
	list, total, err := h.q.MyComplaints(r.Context(), uid, size, offset)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse("complaints", list, total, page, size))
}

// GetComplaint — GET /api/complaints/{id}: автор видит всё, тот, на кого жаловались, — без доказательств.
func (h *Handler) GetComplaint(w http.ResponseWriter, r *http.Request, uid int64) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный id")
		return
	}
	c, err := h.q.GetComplaint(r.Context(), uid, id, false)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// ComplaintTypes — GET /api/complaints/types: типы жалоб для формы.
func (h *Handler) ComplaintTypes(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, model.ComplaintTypes)
}

/* ---------- администратор ---------- */

// AdminComplaints — GET /api/admin/complaints?status=&type=&userId=&lotId=&page=.
func (h *Handler) AdminComplaints(w http.ResponseWriter, r *http.Request, _ int64) {
	qs := r.URL.Query()
	f := model.ComplaintFilter{Status: qs.Get("status"), Type: qs.Get("type")}
	switch f.Status {
	case "", model.ComplaintOpen, model.ComplaintAccepted, model.ComplaintRejected:
	default:
		writeError(w, http.StatusBadRequest, "validation", "status: open, accepted или rejected")
		return
	}
	if f.Type != "" && model.ComplaintTypeLabel(f.Type) == f.Type {
		writeError(w, http.StatusBadRequest, "validation", "Неизвестный тип жалобы")
		return
	}
	if v := qs.Get("userId"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "validation", "Некорректный userId")
			return
		}
		f.UserID = id
	}
	if v := qs.Get("lotId"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "validation", "Некорректный lotId")
			return
		}
		f.LotID = id
	}
	page, size, offset := adminPaging(r)
	list, total, err := h.q.ListComplaints(r.Context(), f, size, offset)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResponse("complaints", list, total, page, size))
}

// AdminComplaint — GET /api/admin/complaints/{id}: жалоба со всеми доказательствами.
func (h *Handler) AdminComplaint(w http.ResponseWriter, r *http.Request, adminID int64) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный id")
		return
	}
	c, err := h.q.GetComplaint(r.Context(), adminID, id, true)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

type resolveComplaintReq struct {
	Decision   string `json:"decision"` // accept | reject
	Comment    string `json:"comment"`
	Penalty    *bool  `json:"penalty"`  // списать рейтинг; по умолчанию — да
	Sanction   string `json:"sanction"` // "" | freeze | block
	FreezeDays *int   `json:"freezeDays"`
	FreezeTill *int64 `json:"freezeUntil"`
}

// AdminResolveComplaint — POST /api/admin/complaints/{id}/resolve.
func (h *Handler) AdminResolveComplaint(w http.ResponseWriter, r *http.Request, adminID int64) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный id")
		return
	}
	var req resolveComplaintReq
	if !decode(w, r, &req) {
		return
	}
	d := db.ComplaintDecision{Penalty: req.Penalty == nil || *req.Penalty}
	switch req.Decision {
	case "accept":
		d.Accept = true
	case "reject":
	default:
		writeError(w, http.StatusBadRequest, "validation", "decision: accept или reject")
		return
	}
	comment, ok := readReason(w, req.Comment, true)
	if !ok {
		return
	}
	d.Comment = comment
	switch req.Sanction {
	case "":
	case model.SanctionFreeze, model.SanctionBlock:
		if !d.Accept {
			writeError(w, http.StatusBadRequest, "validation", "Санкции применяются только при принятии жалобы")
			return
		}
		d.Sanction = req.Sanction
	default:
		writeError(w, http.StatusBadRequest, "validation", "sanction: freeze или block")
		return
	}
	if d.Sanction == model.SanctionFreeze {
		if d.Until, ok = freezeUntil(w, req.FreezeTill, req.FreezeDays); !ok {
			return
		}
	}
	s, err := h.settings(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	res, err := h.q.ResolveComplaint(r.Context(), adminID, id, d, s)
	if err != nil {
		fail(w, r, err)
		return
	}
	if res.Blocked > 0 {
		h.hub.DisconnectUser(res.Blocked)
	}
	h.hub.Dispatch(r.Context(), res.Out)
	writeJSON(w, http.StatusOK, res.Complaint)
}

func setupComplaintRoutes(mux *http.ServeMux, h *Handler) {
	mux.HandleFunc("GET /api/complaints/types", h.ComplaintTypes)
	mux.HandleFunc("POST /api/complaints", h.authed(h.CreateComplaint))
	mux.HandleFunc("GET /api/complaints", h.authed(h.MyComplaints))
	mux.HandleFunc("GET /api/complaints/{id}", h.authed(h.GetComplaint))
}

func init() {
	adminRoutes = append(adminRoutes, func(mux *http.ServeMux, h *Handler) {
		a := h.adminOnly
		mux.HandleFunc("GET /api/admin/complaints", a(h.AdminComplaints))
		mux.HandleFunc("GET /api/admin/complaints/{id}", a(h.AdminComplaint))
		mux.HandleFunc("POST /api/admin/complaints/{id}/resolve", a(h.AdminResolveComplaint))
	})
}
