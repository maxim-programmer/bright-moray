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

func (h *Handler) CreateLot(w http.ResponseWriter, r *http.Request, uid int64) {
	var req createLotReq
	if !decode(w, r, &req) {
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	req.Description = strings.TrimSpace(req.Description)
	if len(req.Images) == 0 && req.Image != "" {
		req.Images = []string{req.Image}
	}

	bad := func(msg string) { writeError(w, http.StatusBadRequest, "validation", msg) }
	settings, err := h.settings(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	params, paramsMsg := model.AuctionInput{
		Step: req.Step, DurationSec: req.DurationSec,
		AntiSnipeWindowSec: req.AntiSnipeWindowSec, AntiSnipeExtendSec: req.AntiSnipeExtendSec,
	}.Resolve()
	switch {
	case req.Title == "" || req.Description == "" || req.Category == "" || req.Subcategory == "":
		bad("Заполните все поля")
		return
	case utf8.RuneCountInString(req.Title) > 300:
		bad("Название не длиннее 300 символов")
		return
	case utf8.RuneCountInString(req.Description) > 5000:
		bad("Описание не длиннее 5000 символов")
		return
	case len(req.Images) == 0:
		bad("Добавьте хотя бы одно фото")
		return
	case len(req.Images) > model.MaxLotImages:
		bad(fmt.Sprintf("Не больше %d фото", model.MaxLotImages))
		return
	case req.StartPrice < 1 || req.StartPrice > maxPrice:
		bad("Стартовая цена: от 1 до 100 000 000")
		return
	case paramsMsg != "":
		bad(paramsMsg)
		return
	}
	ok, err := h.q.SubcategoryExists(r.Context(), req.Category, req.Subcategory)
	if err != nil {
		fail(w, r, err)
		return
	}
	if !ok {
		bad("Подкатегория не принадлежит выбранной категории")
		return
	}
	images, msg := h.resolveImages(req.Images, nil)
	if msg == "" {
		for i, im := range images {
			if im.Thumb == "" { // у нового лота допустимы только свежие загрузки
				msg = "Сначала загрузите картинку через /api/uploads"
				break
			}
			for _, other := range images[:i] {
				if other.URL == im.URL {
					msg = "Одно и то же фото указано дважды"
				}
			}
		}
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
