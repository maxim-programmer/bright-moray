package handler

import (
	"auction/db"
	"auction/logging"
	"auction/model"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"go.uber.org/zap"
)

// Новые загрузки всегда <32 hex>.jpg; старые лоты могут ссылаться на файлы с прежними расширениями.
var (
	uploadRe = regexp.MustCompile(`^/uploads/([a-f0-9]{32})\.jpg$`)
	imageRe  = regexp.MustCompile(`^/uploads/[a-f0-9]{32}(_t)?\.(jpg|png|gif|webp)$`)
)

// resolveImages превращает присланные клиентом url в фото лота.
//
// Url вида /uploads/<32 hex>.jpg с существующими файлом и миниатюрой <32 hex>_t.jpg — свежая загрузка:
// возвращается с миниатюрой. Всё остальное возвращается без неё, и тогда фото годится только
// там, где оно уже прикреплено к лоту: это проверяет БД (SetLotImages). Так бывает со старыми фото:
// их загрузила версия сервера без миниатюр, а имя <32 hex>.jpg у старых и новых файлов одинаковое,
// так что по имени их не различить (миниатюры у них нет, её роль играет сам файл).
//
// attached — url фото, уже прикреплённых к этому лоту (nil — лота ещё нет). Такое фото не
// считается ошибкой, даже если файла миниатюры нет: оно остаётся как было.
// Второе значение — текст ошибки валидации (пусто, если всё хорошо).
func (h *Handler) resolveImages(urls []string, attached map[string]bool) ([]model.LotImage, string) {
	out := make([]model.LotImage, 0, len(urls))
	for _, u := range urls {
		m := uploadRe.FindStringSubmatch(u)
		if m == nil {
			out = append(out, model.LotImage{URL: u})
			continue
		}
		im := model.LotImage{URL: u, Thumb: uploadsURL + m[1] + thumbSuffix + ".jpg"}
		switch {
		case h.uploadExists(im.URL) && h.uploadExists(im.Thumb):
			out = append(out, im)
		case attached[u]:
			out = append(out, model.LotImage{URL: u})
		default:
			return nil, "Картинка не найдена на сервере, загрузите её заново"
		}
	}
	return out, ""
}

func (h *Handler) uploadExists(url string) bool {
	st, err := os.Stat(filepath.Join(h.cfg.UploadDir, filepath.Base(url)))
	return err == nil && st.Mode().IsRegular()
}

// removeGrace — через сколько после изменения в БД файлы убранных фото удаляются с диска.
// Пауза нужна из-за параллельных запросов (например, две вкладки автора): пока один запрос
// убирал фото, другой мог вернуть его в лот; перед удалением ссылки перепроверяются (Unreferenced),
// и такое фото останется. Если сервер перезапустят раньше срока, файл просто останется на диске:
// лишний файл безвреден, он только занимает место.
var removeGrace = 2 * time.Minute

// removeUploads планирует удаление файлов фото, убранных из лотов (см. removeGrace).
// Вызывается после успешной записи в БД; сбой удаления не считается ошибкой запроса.
func (h *Handler) removeUploads(imgs []model.LotImage) {
	if len(imgs) == 0 {
		return
	}
	imgs = append([]model.LotImage(nil), imgs...)
	time.AfterFunc(removeGrace, func() { h.deleteUploads(imgs) })
}

// deleteUploads удаляет с диска файлы, на которые больше не ссылается ни один лот.
func (h *Handler) deleteUploads(imgs []model.LotImage) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	lg := h.logger().With(zap.String("component", logging.ComponentHandler))
	seen := map[string]bool{}
	for _, im := range h.q.Unreferenced(ctx, imgs) {
		for _, u := range []string{im.URL, im.Thumb} {
			// у старых фото миниатюры нет: thumb совпадает с url. Имя проверяем по шаблону,
			// чтобы в путь не попало ничего лишнего
			if u == "" || seen[u] || !imageRe.MatchString(u) {
				continue
			}
			seen[u] = true
			if err := os.Remove(filepath.Join(h.cfg.UploadDir, filepath.Base(u))); err != nil && !errors.Is(err, os.ErrNotExist) {
				lg.Warn("failed to remove uploaded file", zap.String("file", u), zap.Error(err))
			}
		}
	}
}

type setImagesReq struct {
	Images []string `json:"images"` // url из POST /api/uploads или уже прикреплённых фото; первое — главное
}

// SetLotImages — PUT /api/lots/{id}/images: автор задаёт полный набор фото лота
// (добавить, удалить, поменять порядок, выбрать главное — всё одним запросом).
// Правила статусов и возврат на модерацию описаны у db.SetLotImages.
func (h *Handler) SetLotImages(w http.ResponseWriter, r *http.Request, uid int64) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Лот не найден")
		return
	}
	var req setImagesReq
	if !decode(w, r, &req) {
		return
	}
	bad := func(msg string) { writeError(w, http.StatusBadRequest, "validation", msg) }
	if len(req.Images) < 1 || len(req.Images) > model.MaxLotImages {
		bad(fmt.Sprintf("Нужно от 1 до %d фото", model.MaxLotImages))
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
	want, msg := h.resolveImages(req.Images, attached)
	if msg != "" {
		bad(msg)
		return
	}

	res, err := h.q.SetLotImages(r.Context(), uid, id, want)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "Лот не найден")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	h.removeUploads(res.Removed)
	if res.Changed {
		fields := []zap.Field{zap.Int64("lot_id", id), zap.Int("photos", len(res.Lot.Images)), zap.Int("removed", len(res.Removed))}
		if res.Resubmitted {
			fields = append(fields, zap.String("from_status", res.PrevStatus), zap.String("status", res.Lot.Status))
		}
		logging.FromContext(r.Context(), logging.ComponentHandler).Info("lot images updated", fields...)
	}
	writeJSON(w, http.StatusOK, res.Lot)
}
