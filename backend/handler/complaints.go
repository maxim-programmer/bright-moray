package handler

import (
	"auction/db"
	"auction/model"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Жалобы на пользователей (подача по категориям) и их рассмотрение администратором. Переписку по жалобе на
// общение администратор открывает отдельными запросами, и каждое чтение попадает в журнал — см. db/complaints_chat.go.

type complaintReq struct {
	Category    string   `json:"category"` // chat | auction | profile | other
	LotID       int64    `json:"lotId"`    // только для auction
	TargetID    int64    `json:"targetId"`
	Type        string   `json:"type"`
	Description string   `json:"description"`
	Images      []string `json:"images"`     // ссылки из POST /api/uploads
	AttachChat  bool     `json:"attachChat"` // auction: приложить последние сообщения переписки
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
	if req.TargetID <= 0 {
		writeError(w, http.StatusBadRequest, "validation", "Укажите пользователя")
		return
	}
	if req.Category == model.CategoryAuction && req.LotID <= 0 {
		writeError(w, http.StatusBadRequest, "validation", "Выберите лот")
		return
	}
	images, msg := h.complaintImages(req.Images)
	if msg != "" {
		writeError(w, http.StatusBadRequest, "validation", msg)
		return
	}
	c, err := h.q.CreateComplaint(r.Context(), uid, db.NewComplaint{
		Category: req.Category, LotID: req.LotID, TargetID: req.TargetID, Type: req.Type, Description: desc,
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

// ComplaintCategories — GET /api/complaints/categories: категории и причины для формы.
func (h *Handler) ComplaintCategories(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, model.ComplaintCategories)
}

// ComplaintOptions — GET /api/users/{id}/complaint-options: что можно указать в жалобе на этого пользователя.
func (h *Handler) ComplaintOptions(w http.ResponseWriter, r *http.Request, uid int64) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Пользователь не найден")
		return
	}
	o, err := h.q.ComplaintOptions(r.Context(), uid, id)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

/* ---------- администратор ---------- */

// AdminComplaints — GET /api/admin/complaints?status=&category=&type=&userId=&lotId=&page=.
func (h *Handler) AdminComplaints(w http.ResponseWriter, r *http.Request, _ int64) {
	qs := r.URL.Query()
	f := model.ComplaintFilter{Status: qs.Get("status"), Category: qs.Get("category"), Type: qs.Get("type")}
	switch f.Status {
	case "", model.ComplaintOpen, model.ComplaintAccepted, model.ComplaintRejected:
	default:
		writeError(w, http.StatusBadRequest, "validation", "status: open, accepted или rejected")
		return
	}
	if f.Category != "" {
		cat, ok := model.ComplaintCategoryByID(f.Category)
		if !ok {
			writeError(w, http.StatusBadRequest, "validation", "category: chat, auction, profile или other")
			return
		}
		if f.Type != "" && !cat.Allows(f.Type) {
			writeError(w, http.StatusBadRequest, "validation", "Такой причины нет в этой категории")
			return
		}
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

// AdminComplaint — GET /api/admin/complaints/{id}: жалоба с доказательствами; переписка по жалобе
// на общение — отдельно (evidence, messages).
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

// AdminComplaintEvidence — GET /api/admin/complaints/{id}/evidence: сообщения, прикреплённые к жалобе на
// общение в чате. Пишется в журнал.
func (h *Handler) AdminComplaintEvidence(w http.ResponseWriter, r *http.Request, adminID int64) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный id")
		return
	}
	v, err := h.q.AdminComplaintEvidence(r.Context(), adminID, id)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// AdminComplaintDialog — GET /api/admin/complaints/{id}/messages?before=&limit=: вся переписка по нерассмотренной
// жалобе на общение до момента её подачи. Каждая страница пишется в журнал.
func (h *Handler) AdminComplaintDialog(w http.ResponseWriter, r *http.Request, adminID int64) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный id")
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
	v, err := h.q.AdminComplaintDialog(r.Context(), adminID, id, before, limit)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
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
	mux.HandleFunc("GET /api/complaints/categories", h.ComplaintCategories)
	mux.HandleFunc("GET /api/users/{id}/complaint-options", h.authed(h.ComplaintOptions))
	mux.HandleFunc("POST /api/complaints", h.authed(h.CreateComplaint))
	mux.HandleFunc("GET /api/complaints", h.authed(h.MyComplaints))
	mux.HandleFunc("GET /api/complaints/{id}", h.authed(h.GetComplaint))
}

func init() {
	adminRoutes = append(adminRoutes, func(mux *http.ServeMux, h *Handler) {
		a := h.adminOnly
		mux.HandleFunc("GET /api/admin/complaints", a(h.AdminComplaints))
		mux.HandleFunc("GET /api/admin/complaints/{id}", a(h.AdminComplaint))
		mux.HandleFunc("GET /api/admin/complaints/{id}/evidence", a(h.AdminComplaintEvidence))
		mux.HandleFunc("GET /api/admin/complaints/{id}/messages", a(h.AdminComplaintDialog))
		mux.HandleFunc("POST /api/admin/complaints/{id}/resolve", a(h.AdminResolveComplaint))
	})
}
