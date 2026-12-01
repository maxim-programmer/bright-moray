package model

import (
	"fmt"
	"strings"
)

// Параметры аукциона задаёт автор лота при его создании. Правила проверки собраны здесь, чтобы
// создание лота, правка администратором и ставки опирались на одни и те же числа.
//
// Эти же границы продублированы на фронтенде (frontend/src/auctionParams.js) и в ограничениях БД
// (миграция 008); при изменении значений меняйте все три места.
const (
	MinStep     = 1
	MaxStep     = 100_000_000 // не больше максимальной цены лота
	DefaultStep = 1

	MinDurationSec     = 60                // 1 минута
	MaxDurationSec     = 30 * 24 * 60 * 60 // 30 суток
	DefaultDurationSec = 24 * 60 * 60      // 1 сутки

	// Антиснайп: окно — за сколько секунд до конца ставка продлевает аукцион, продление — на сколько.
	// Оба значения положительны либо оба равны нулю (продление выключено).
	MinAntiSnipeSec     = 1
	MaxAntiSnipeSec     = 24 * 60 * 60
	DefaultAntiSnipeSec = 2 * 60 // и окно, и продление
)

// AuctionInput — параметры так, как их прислал клиент: nil значит «не указано».
type AuctionInput struct {
	Step               *int
	DurationSec        *int64
	AntiSnipeWindowSec *int
	AntiSnipeExtendSec *int
}

// AuctionParams — итоговые параметры аукциона.
type AuctionParams struct {
	Step               int   `json:"step"`               // минимальный шаг ставки, ₽
	DurationSec        int64 `json:"durationSec"`        // длительность аукциона
	AntiSnipeWindowSec int   `json:"antiSnipeWindowSec"` // ставка в последние N секунд продлевает аукцион; 0 — выключено
	AntiSnipeExtendSec int   `json:"antiSnipeExtendSec"` // …на N секунд; 0 — выключено
}

// AntiSnipeEnabled сообщает, что продление включено.
func (p AuctionParams) AntiSnipeEnabled() bool {
	return p.AntiSnipeWindowSec > 0 && p.AntiSnipeExtendSec > 0
}

// With возвращает параметры с заменёнными полями, которые указаны в in; остальные не меняются.
// Значения по умолчанию не подставляются — это для правки уже существующего лота.
func (p AuctionParams) With(in AuctionInput) AuctionParams {
	if in.Step != nil {
		p.Step = *in.Step
	}
	if in.DurationSec != nil {
		p.DurationSec = *in.DurationSec
	}
	if in.AntiSnipeWindowSec != nil {
		p.AntiSnipeWindowSec = *in.AntiSnipeWindowSec
	}
	if in.AntiSnipeExtendSec != nil {
		p.AntiSnipeExtendSec = *in.AntiSnipeExtendSec
	}
	return p
}

// Resolve подставляет значения по умолчанию вместо неуказанных и проверяет результат.
// Возвращает текст ошибки для пользователя или "".
//
// Правила по умолчанию: шаг 1 ₽, длительность 1 сутки, окно и продление по 2 минуты (окно при этом
// не больше длительности — иначе у короткого аукциона значение по умолчанию само бы нарушало правило).
// Явный 0 в одном из значений антиснайпа отключает продление, если второе значение не указано.
func (in AuctionInput) Resolve() (AuctionParams, string) {
	p := AuctionParams{
		Step:               DefaultStep,
		DurationSec:        DefaultDurationSec,
		AntiSnipeWindowSec: DefaultAntiSnipeSec,
		AntiSnipeExtendSec: DefaultAntiSnipeSec,
	}
	if in.Step != nil {
		p.Step = *in.Step
	}
	if in.DurationSec != nil {
		p.DurationSec = *in.DurationSec
	}
	if in.AntiSnipeWindowSec == nil && p.DurationSec > 0 && int64(p.AntiSnipeWindowSec) > p.DurationSec {
		p.AntiSnipeWindowSec = int(p.DurationSec)
	}
	switch {
	case in.AntiSnipeWindowSec != nil && in.AntiSnipeExtendSec == nil && *in.AntiSnipeWindowSec == 0:
		p.AntiSnipeExtendSec = 0
	case in.AntiSnipeExtendSec != nil && in.AntiSnipeWindowSec == nil && *in.AntiSnipeExtendSec == 0:
		p.AntiSnipeWindowSec = 0
	}
	if in.AntiSnipeWindowSec != nil {
		p.AntiSnipeWindowSec = *in.AntiSnipeWindowSec
	}
	if in.AntiSnipeExtendSec != nil {
		p.AntiSnipeExtendSec = *in.AntiSnipeExtendSec
	}
	return p, p.Validate()
}

// Validate проверяет параметры по отдельности и в связке; возвращает текст ошибки или "".
func (p AuctionParams) Validate() string {
	switch {
	case p.Step < MinStep || p.Step > MaxStep:
		return fmt.Sprintf("Минимальный шаг ставки: от %s до %s ₽", spaced(MinStep), spaced(MaxStep))
	case p.DurationSec < MinDurationSec || p.DurationSec > MaxDurationSec:
		return fmt.Sprintf("Длительность: от %s до %s", FormatDuration(MinDurationSec), FormatDuration(MaxDurationSec))
	case p.AntiSnipeWindowSec < 0 || p.AntiSnipeWindowSec > MaxAntiSnipeSec:
		return fmt.Sprintf("«Ставка в последние»: от %s до %s", FormatDuration(MinAntiSnipeSec), FormatDuration(MaxAntiSnipeSec))
	case p.AntiSnipeExtendSec < 0 || p.AntiSnipeExtendSec > MaxAntiSnipeSec:
		return fmt.Sprintf("«Продлить на»: от %s до %s", FormatDuration(MinAntiSnipeSec), FormatDuration(MaxAntiSnipeSec))
	case (p.AntiSnipeWindowSec == 0) != (p.AntiSnipeExtendSec == 0):
		return "Заполните оба поля продления или отметьте «Не продлевать аукцион»"
	case int64(p.AntiSnipeWindowSec) > p.DurationSec:
		return fmt.Sprintf("«Ставка в последние» (%s) не может быть больше длительности аукциона (%s)",
			FormatDuration(int64(p.AntiSnipeWindowSec)), FormatDuration(p.DurationSec))
	}
	return ""
}

// FormatDuration записывает длительность коротко, как на сайте: «1 д 2 ч 3 мин 4 с». Ноль — «0 с».
func FormatDuration(sec int64) string {
	if sec <= 0 {
		return "0 с"
	}
	var parts []string
	for _, u := range []struct {
		size int64
		name string
	}{{86400, "д"}, {3600, "ч"}, {60, "мин"}, {1, "с"}} {
		if n := sec / u.size; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, u.name))
			sec -= n * u.size
		}
	}
	return strings.Join(parts, " ")
}

// spaced разделяет разряды неразрывными пробелами: 100000000 → «100 000 000».
func spaced(n int) string {
	s := fmt.Sprint(n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteString("\u00a0")
		}
		b.WriteRune(c)
	}
	return b.String()
}
