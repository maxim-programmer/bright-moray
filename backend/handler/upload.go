package handler

import (
	"auction/imaging"
	"auction/logging"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"go.uber.org/zap"
)

const maxUpload = 5 << 20 // 5 МБ на один файл

// Тип картинки по содержимому (то, что вернул http.DetectContentType).
var imageKinds = map[string]string{
	"image/jpeg": "jpeg",
	"image/png":  "png",
	"image/gif":  "gif",
	"image/webp": "webp",
}

// Допустимые расширения имени файла и тип, который они обещают.
var imageExts = map[string]string{
	".jpg":  "jpeg",
	".jpeg": "jpeg",
	".png":  "png",
	".gif":  "gif",
	".webp": "webp",
}

// Типы, которые браузеры и клиенты заявляют в заголовке части multipart (кроме канонических).
var declaredAliases = map[string]string{
	"image/jpg":   "jpeg",
	"image/pjpeg": "jpeg",
}

const (
	uploadsURL  = "/uploads/"
	thumbSuffix = "_t" // <имя>.jpg — фото, <имя>_t.jpg — его миниатюра
)

// Upload принимает multipart-поле "file" и возвращает {"url": "/uploads/<имя>.jpg", "thumb": "/uploads/<имя>_t.jpg"}.
//
// Файл проверяется по трём признакам, и они должны совпасть: содержимое (определяется по самим
// байтам), расширение имени и заявленный клиентом Content-Type. Затем картинка перекодируется:
// основное фото (до 1600 px по длинной стороне) и миниатюра для каталога (до 640 px), оба в JPEG
// без метаданных. На диске лежат только эти два файла, в БД попадают пути к ним.
func (h *Handler) Upload(w http.ResponseWriter, r *http.Request, uid int64) {
	if !h.uploadRate.allow(strconv.FormatInt(uid, 10)) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "Слишком много загрузок, попробуйте через несколько минут")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload+(1<<20))
	file, hdr, err := r.FormFile("file")
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "Картинка больше 5 МБ")
			return
		}
		writeError(w, http.StatusBadRequest, "bad_upload", "Передайте картинку в поле file (до 5 МБ)")
		return
	}
	defer file.Close()
	defer r.MultipartForm.RemoveAll()

	if hdr.Size > maxUpload {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", "Картинка больше 5 МБ")
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, maxUpload+1))
	if err != nil {
		fail(w, r, err)
		return
	}
	if len(data) > maxUpload {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", "Картинка больше 5 МБ")
		return
	}

	kind, ok := imageKinds[http.DetectContentType(data)]
	if !ok {
		writeError(w, http.StatusUnsupportedMediaType, "bad_type", "Допустимы JPEG, PNG, GIF и WebP")
		return
	}
	if !uploadMatches(kind, hdr.Filename, hdr.Header.Get("Content-Type")) {
		writeError(w, http.StatusUnsupportedMediaType, "bad_type",
			"Расширение или тип файла не совпадают с его содержимым. Допустимы JPEG, PNG, GIF и WebP")
		return
	}

	res, err := imaging.Process(r.Context(), data)
	switch {
	case errors.Is(err, imaging.ErrFormat):
		writeError(w, http.StatusUnprocessableEntity, "bad_image", "Файл повреждён или не открывается как картинка")
		return
	case errors.Is(err, imaging.ErrTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", "Слишком большое разрешение: до 36 мегапикселей")
		return
	case err != nil:
		fail(w, r, err)
		return
	}

	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		fail(w, r, err)
		return
	}
	base := hex.EncodeToString(raw)
	fullName, thumbName := base+".jpg", base+thumbSuffix+".jpg"

	if err := os.MkdirAll(h.cfg.UploadDir, 0o755); err != nil {
		fail(w, r, err)
		return
	}
	fullPath := filepath.Join(h.cfg.UploadDir, fullName)
	thumbPath := filepath.Join(h.cfg.UploadDir, thumbName)
	if err := writeNewFile(fullPath, res.Full); err != nil {
		fail(w, r, err)
		return
	}
	if err := writeNewFile(thumbPath, res.Thumb); err != nil {
		os.Remove(fullPath)
		fail(w, r, err)
		return
	}
	logging.FromContext(r.Context(), logging.ComponentHandler).Info("file uploaded",
		zap.String("file", fullName), zap.Int("source_bytes", len(data)),
		zap.Int("full_bytes", len(res.Full)), zap.Int("thumb_bytes", len(res.Thumb)))
	writeJSON(w, http.StatusCreated, map[string]string{
		"url":   uploadsURL + fullName,
		"thumb": uploadsURL + thumbName,
	})
}

// uploadMatches: расширение имени и заявленный тип (если они есть) не противоречат содержимому.
// Отсутствующее расширение или тип не мешают: решает содержимое.
func uploadMatches(kind, filename, declared string) bool {
	if ext := strings.ToLower(filepath.Ext(filename)); ext != "" && imageExts[ext] != kind {
		return false
	}
	declared = strings.ToLower(strings.TrimSpace(strings.SplitN(declared, ";", 2)[0]))
	if declared == "" || declared == "application/octet-stream" {
		return true
	}
	if k, ok := declaredAliases[declared]; ok {
		return k == kind
	}
	return imageKinds[declared] == kind
}

// writeNewFile создаёт файл (имя не должно существовать) и пишет в него data;
// при ошибке недописанный файл удаляется.
func writeNewFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return err
	}
	return nil
}

// ServeUpload отдаёт загруженные файлы. Имена случайные и неизменяемые — кэш можно делать вечным.
func (h *Handler) ServeUpload(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if filepath.Base(name) != name || name == "." || name == ".." {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, filepath.Join(h.cfg.UploadDir, name))
}
