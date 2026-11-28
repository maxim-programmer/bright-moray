// Package imaging обрабатывает загруженные фото: проверяет, что это действительно картинка,
// уменьшает её, поворачивает по EXIF и готовит миниатюру для каталога.
//
// На выходе всегда JPEG без метаданных: геолокация и прочий EXIF из присланного файла
// не попадают на сайт, а любой «полиглот» (файл, одновременно картинка и что-то ещё)
// перекодируется в обычную картинку.
package imaging

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/gif" // регистрирует декодер GIF для image.Decode
	"image/jpeg"
	_ "image/png" // регистрирует декодер PNG для image.Decode

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // регистрирует декодер WebP для image.Decode
)

const (
	// MaxPixels — максимум пикселей на входе (ширина × высота). Декодированная картинка
	// занимает в памяти до 4 байт на пиксель, поэтому «бомбы» режем по заголовку, до декодирования.
	MaxPixels = 36_000_000

	FullSide  = 1600 // длинная сторона основного фото, пикселей (меньшие картинки не растягиваем)
	ThumbSide = 640  // длинная сторона миниатюры для каталога

	fullQuality  = 85
	thumbQuality = 80

	// одновременно в обработке не больше двух картинок: пик памяти ограничен
	maxParallel = 2
)

var (
	// ErrFormat — файл не картинка (или повреждён, или формат не поддерживается).
	ErrFormat = errors.New("imaging: unsupported or corrupt image")
	// ErrTooLarge — слишком много пикселей.
	ErrTooLarge = errors.New("imaging: image has too many pixels")
)

var slots = make(chan struct{}, maxParallel)

// Result — готовые к записи на диск файлы (оба JPEG).
type Result struct {
	Full  []byte
	Thumb []byte
}

// Process декодирует data (JPEG, PNG, GIF — первый кадр, WebP) и возвращает
// основное фото и миниатюру. Прозрачность заливается белым.
func Process(ctx context.Context, data []byte) (Result, error) {
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}

	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return Result{}, ErrFormat
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return Result{}, ErrTooLarge
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Result{}, ErrFormat
	}

	orientation := 1
	if format == "jpeg" {
		orientation = jpegOrientation(data)
	}

	// Сначала уменьшаем, потом поворачиваем: поворот дешевле на маленькой картинке.
	// Ограничение по длинной стороне от поворота не меняется.
	full := orient(fit(src, FullSide), orientation)
	thumb := fit(full, ThumbSide)

	var res Result
	if res.Full, err = encode(full, fullQuality); err != nil {
		return Result{}, err
	}
	if res.Thumb, err = encode(thumb, thumbQuality); err != nil {
		return Result{}, err
	}
	return res, nil
}

func encode(img image.Image, quality int) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// fit вписывает картинку в квадрат side×side (только уменьшает) и кладёт её на белый фон.
func fit(src image.Image, side int) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > side || h > side {
		if w >= h {
			h = max(1, h*side/w)
			w = side
		} else {
			w = max(1, w*side/h)
			h = side
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range dst.Pix {
		dst.Pix[i] = 0xff // непрозрачный белый
	}
	if w == b.Dx() && h == b.Dy() {
		draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Over)
	} else {
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	}
	return dst
}

// orient применяет EXIF-ориентацию (значения 1–8), чтобы фото с телефона не оказалось на боку:
// после перекодирования EXIF пропадает, и браузер сам уже ничего не повернёт.
func orient(src *image.RGBA, o int) *image.RGBA {
	if o < 2 || o > 8 {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := w, h
	if o >= 5 { // 5–8 меняют ширину и высоту местами
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var nx, ny int
			switch o {
			case 2: // зеркально по горизонтали
				nx, ny = w-1-x, y
			case 3: // на 180°
				nx, ny = w-1-x, h-1-y
			case 4: // зеркально по вертикали
				nx, ny = x, h-1-y
			case 5: // транспонирование
				nx, ny = y, x
			case 6: // на 90° по часовой
				nx, ny = h-1-y, x
			case 7: // транспонирование + поворот на 180°
				nx, ny = h-1-y, w-1-x
			case 8: // на 90° против часовой
				nx, ny = y, w-1-x
			}
			so, do := src.PixOffset(x, y), dst.PixOffset(nx, ny)
			copy(dst.Pix[do:do+4], src.Pix[so:so+4])
		}
	}
	return dst
}
