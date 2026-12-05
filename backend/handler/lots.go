package handler

import (
	"auction/db"
	"auction/logging"
	"auction/model"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.uber.org/zap"
)

const maxPrice = 100_000_000

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func (h *Handler) ListLots(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	f := model.LotFilter{
		Category: qs.Get("category"),
		Sub:      qs.Get("sub"),
		Q:        qs.Get("q"),
		Status:   qs.Get("status"),
		Sort:     qs.Get("sort"),
		PriceMin: atoi(qs.Get("priceMin")),
		PriceMax: atoi(qs.Get("priceMax")),
		DormID:   atoi(qs.Get("dormId")),
	}
	switch f.Status {
	case "":
		f.Status = "active"
	case "active", "finished", "all":
	default:
		writeError(w, http.StatusBadRequest, "validation", "status: active, finished или all")
		return
	}

	total, err := h.q.CountLots(r.Context(), f)
	if err != nil {
		fail(w, r, err)
		return
	}
	pages := (total + db.PageSize - 1) / db.PageSize
	if pages < 1 {
		pages = 1
	}
	page := atoi(qs.Get("page"))
	if page < 1 {
		page = 1
	}
	if page > pages {
		page = pages
	}
	lots, err := h.q.ListLots(r.Context(), h.userID(r), f, db.PageSize, (page-1)*db.PageSize)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"lots": lots, "page": page, "totalPages": pages, "total": total,
	})
}

type createLotReq struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	// Images — от 1 до 5 url из POST /api/uploads; первое фото главное.
	Images []string `json:"images"`
	// Image — устаревший вариант для одного фото; то же, что images из одного элемента.
	Image       string `json:"image"`
	Category    string `json:"category"`
	Subcategory string `json:"subcategory"`
	StartPrice  int    `json:"startPrice"`
	// Параметры аукциона задаёт автор. Не указанные берутся по умолчанию (model.AuctionInput.Resolve):
	// шаг 1 ₽, длительность 1 сутки, окно и время продления по 2 минуты. Явные нули в обоих полях
	// антиснайпа отключают продление.
	Step               *int   `json:"step"`
	DurationSec        *int64 `json:"durationSec"`
	AntiSnipeWindowSec *int   `json:"antiSnipeWindowSec"`
	AntiSnipeExtendSec *int   `json:"antiSnipeExtendSec"`
}

// checkLotForm нормализует и проверяет поля лота — одинаково при создании и при правке автором.
// Возвращает итоговые параметры аукциона и текст ошибки ("" — всё верно). Фото проверяются отдельно.
func (h *Handler) checkLotForm(r *http.Request, req *createLotReq) (model.AuctionParams, string, error) {
	req.Title = strings.TrimSpace(req.Title)
	req.Description = strings.TrimSpace(req.Description)
	if len(req.Images) == 0 && req.Image != "" {
		req.Images = []string{req.Image}
	}
	params, paramsMsg := model.AuctionInput{
		Step: req.Step, DurationSec: req.DurationSec,
		AntiSnipeWindowSec: req.AntiSnipeWindowSec, AntiSnipeExtendSec: req.AntiSnipeExtendSec,
	}.Resolve()
	switch {
	case req.Title == "" || req.Description == "" || req.Category == "" || req.Subcategory == "":
		return params, "Заполните все поля", nil
	case utf8.RuneCountInString(req.Title) > 300:
		return params, "Название не длиннее 300 символов", nil
	case utf8.RuneCountInString(req.Description) > 5000:
		return params, "Описание не длиннее 5000 символов", nil
	case len(req.Images) == 0:
		return params, "Добавьте хотя бы одно фото", nil
	case len(req.Images) > model.MaxLotImages:
		return params, fmt.Sprintf("Не больше %d фото", model.MaxLotImages), nil
	case req.StartPrice < 1 || req.StartPrice > maxPrice:
		return params, "Стартовая цена: от 1 до 100 000 000", nil
	case paramsMsg != "":
		return params, paramsMsg, nil
	}
	ok, err := h.q.SubcategoryExists(r.Context(), req.Category, req.Subcategory)
	if err != nil {
		return params, "", err
	}
	if !ok {
		return params, "Подкатегория не принадлежит выбранной категории", nil
	}
	return params, "", nil
}

// sameURLTwice: одно и то же фото указано в списке дважды.
func sameURLTwice(images []model.LotImage) bool {
	seen := make(map[string]bool, len(images))
	for _, im := range images {
		if seen[im.URL] {
			return true
		}
		seen[im.URL] = true
	}
	return false
}

func (h *Handler) CreateLot(w http.ResponseWriter, r *http.Request, uid int64) {
	var req createLotReq
	if !decode(w, r, &req) {
		return
	}
	bad := func(msg string) { writeError(w, http.StatusBadRequest, "validation", msg) }
	settings, err := h.settings(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	params, msg, err := h.checkLotForm(r, &req)
	if err != nil {
		fail(w, r, err)
		return
	}
	if msg != "" {
		bad(msg)
		return
	}
	images, msg := h.resolveImages(req.Images, nil)
	if msg == "" {
		for _, im := range images {
			if im.Thumb == "" { // у нового лота допустимы только свежие загрузки
				msg = "Сначала загрузите картинку через /api/uploads"
				break
			}
		}
	}
	if msg == "" && sameURLTwice(images) {
		msg = "Одно и то же фото указано дважды"
	}
	if msg != "" {
		bad(msg)
		return
	}

	lot, err := h.q.CreateLot(r.Context(), uid, db.NewLot{
		Title: req.Title, Description: req.Description, Images: images,
		Category: req.Category, Subcategory: req.Subcategory,
		StartPrice: req.StartPrice, Params: params,
		Moderation: db.ModerationPolicy{
			MinAuctions:    settings.ModerationMinAuctions,
			MaxLotsPerHour: settings.ModerationLotsPerHour,
		},
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	// Лот либо ждёт модерации (pending): таймер завершения появится, когда аукцион начнётся, —
	// либо прошёл проверку автоматически и уже active: таймер ставим сразу.
	lg := logging.FromContext(r.Context(), logging.ComponentHandler)
	if lot.Status == model.StatusActive {
		h.hub.LotCreated(lot.ID, time.UnixMilli(lot.EndsAt))
		lg.Info("lot created and published without moderation", zap.Int64("lot_id", lot.ID))
	} else {
		lg.Info("lot created", zap.Int64("lot_id", lot.ID))
	}
	writeJSON(w, http.StatusCreated, lot)
}

// EditLot — PUT /api/lots/{id}: автор присылает лот целиком (те же поля, что при создании).
// Что и когда можно править, описано у db.EditOwnLot.
func (h *Handler) EditLot(w http.ResponseWriter, r *http.Request, uid int64) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Лот не найден")
		return
	}
	var req createLotReq
	if !decode(w, r, &req) {
		return
	}
	bad := func(msg string) { writeError(w, http.StatusBadRequest, "validation", msg) }
	settings, err := h.settings(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	params, msg, err := h.checkLotForm(r, &req)
	if err != nil {
		fail(w, r, err)
		return
	}
	if msg != "" {
		bad(msg)
		return
	}
	cur, err := h.q.LotImages(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	attached := make(map[string]bool, len(cur))
	for _, im := range cur {
		attached[im.URL] = true
	}
	images, msg := h.resolveImages(req.Images, attached)
	if msg == "" && sameURLTwice(images) {
		msg = "Одно и то же фото указано дважды"
	}
	if msg != "" {
		bad(msg)
		return
	}

	res, err := h.q.EditOwnLot(r.Context(), uid, id, db.OwnLotEdit{
		Title: req.Title, Description: req.Description, Category: req.Category, Subcategory: req.Subcategory,
		StartPrice: req.StartPrice, Params: params, Images: images,
	}, db.ModerationPolicy{MinAuctions: settings.ModerationMinAuctions, MaxLotsPerHour: settings.ModerationLotsPerHour})
	switch {
	case errors.Is(err, db.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "Лот не найден")
		return
	case errors.Is(err, db.ErrBadRef):
		bad("Подкатегория не принадлежит выбранной категории")
		return
	case err != nil:
		fail(w, r, err)
		return
	}
	h.removeUploads(res.Removed)
	if res.Changed && res.WasActive {
		// идущий аукцион: таймер переставляется на новый срок (или снимается, если лот ушёл на модерацию),
		// а зрители страницы лота получают lot_updated и перечитывают его
		h.hub.LotEdited(r.Context(), id, res.StillActive)
	}
	if res.Changed {
		fields := []zap.Field{zap.Int64("lot_id", id), zap.String("from_status", res.PrevStatus), zap.String("status", res.Lot.Status)}
		logging.FromContext(r.Context(), logging.ComponentHandler).Info("lot edited by author", fields...)
	}
	writeJSON(w, http.StatusOK, map[string]any{"lot": res.Lot, "changed": res.Changed, "resubmitted": res.Resubmitted})
}

func (h *Handler) GetLot(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Лот не найден")
		return
	}
	lot, err := h.q.GetLot(r.Context(), h.userID(r), id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "Лот не найден")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, lot)
}

func (h *Handler) CancelLot(w http.ResponseWriter, r *http.Request, uid int64) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Лот не найден")
		return
	}
	if err := h.hub.CancelLot(r.Context(), id, uid); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "Лот не найден")
			return
		}
		fail(w, r, err)
		return
	}
	lot, err := h.q.GetLot(r.Context(), uid, id)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, lot)
}

func (h *Handler) SimilarLots(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Лот не найден")
		return
	}
	lots, err := h.q.SimilarLots(r.Context(), h.userID(r), id, 4)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, lots)
}

func (h *Handler) RandomLot(w http.ResponseWriter, r *http.Request) {
	id, err := h.q.RandomLotID(r.Context(), r.URL.Query().Get("category"), r.URL.Query().Get("sub"))
	if err != nil {
		fail(w, r, err)
		return
	}
	if id == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"id": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"id": id})
}

/* ---------- мои лоты и ставки ---------- */

func (h *Handler) MyLots(w http.ResponseWriter, r *http.Request, uid int64) {
	lots, err := h.q.ListLots(r.Context(), uid, model.LotFilter{Status: "all", AuthorID: uid, All: true}, 0, 0)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, lots)
}

func (h *Handler) MyBidLots(w http.ResponseWriter, r *http.Request, uid int64) {
	lots, err := h.q.ListLots(r.Context(), uid, model.LotFilter{Status: "all", BidderID: uid, All: true}, 0, 0)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, lots)
}

func (h *Handler) MyStats(w http.ResponseWriter, r *http.Request, uid int64) {
	stats, err := h.q.GetUserStats(r.Context(), uid)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

/* ---------- ставки ---------- */

func (h *Handler) GetLotBids(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Лот не найден")
		return
	}
	bids, err := h.q.GetLotBidsFor(r.Context(), h.userID(r), id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "Лот не найден")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, bids)
}

type placeBidReq struct {
	Amount int `json:"amount"`
}

func (h *Handler) PlaceBid(w http.ResponseWriter, r *http.Request, uid int64) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Лот не найден")
		return
	}
	var req placeBidReq
	if !decode(w, r, &req) {
		return
	}
	if req.Amount <= 0 {
		writeError(w, http.StatusBadRequest, "validation", "Укажите сумму ставки")
		return
	}
	placed, err := h.hub.PlaceBid(r.Context(), id, uid, req.Amount)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "Лот не найден")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	lot, err := h.q.GetLot(r.Context(), uid, id)
	if err != nil {
		fail(w, r, err)
		return
	}
	// extended = true: сработал антиснайп, lot.endsAt уже продлён
	writeJSON(w, http.StatusCreated, map[string]any{"bid": placed.Bid, "lot": lot, "extended": placed.Extended})
}
