package model

import (
	"strings"
	"testing"
)

func ip(v int) *int      { return &v }
func i64(v int64) *int64 { return &v }

func TestResolveDefaults(t *testing.T) {
	p, msg := AuctionInput{}.Resolve()
	if msg != "" {
		t.Fatalf("значения по умолчанию отклонены: %s", msg)
	}
	want := AuctionParams{Step: DefaultStep, DurationSec: DefaultDurationSec,
		AntiSnipeWindowSec: DefaultAntiSnipeSec, AntiSnipeExtendSec: DefaultAntiSnipeSec}
	if p != want {
		t.Errorf("Resolve() = %+v, want %+v", p, want)
	}
}

func TestResolve(t *testing.T) {
	tests := []struct {
		name    string
		in      AuctionInput
		want    AuctionParams
		wantErr string // подстрока ошибки; "" — ошибки нет
	}{
		{"всё указано",
			AuctionInput{ip(50), i64(3600), ip(300), ip(600)},
			AuctionParams{50, 3600, 300, 600}, ""},
		{"короткий аукцион: окно по умолчанию обрезается до длительности",
			AuctionInput{DurationSec: i64(60)},
			AuctionParams{1, 60, 60, 120}, ""},
		{"явное окно длиннее аукциона — ошибка (его не обрезаем)",
			AuctionInput{DurationSec: i64(900), AntiSnipeWindowSec: ip(1800)},
			AuctionParams{}, "не может быть длиннее"},
		{"окно равно длительности — можно",
			AuctionInput{DurationSec: i64(900), AntiSnipeWindowSec: ip(900)},
			AuctionParams{1, 900, 900, 120}, ""},
		{"окно на секунду длиннее — ошибка",
			AuctionInput{DurationSec: i64(900), AntiSnipeWindowSec: ip(901)},
			AuctionParams{}, "не может быть длиннее"},
		{"оба нуля — продление выключено",
			AuctionInput{AntiSnipeWindowSec: ip(0), AntiSnipeExtendSec: ip(0)},
			AuctionParams{1, DefaultDurationSec, 0, 0}, ""},
		{"явный 0 в окне без продления выключает продление",
			AuctionInput{AntiSnipeWindowSec: ip(0)},
			AuctionParams{1, DefaultDurationSec, 0, 0}, ""},
		{"явный 0 в продлении без окна выключает продление",
			AuctionInput{AntiSnipeExtendSec: ip(0)},
			AuctionParams{1, DefaultDurationSec, 0, 0}, ""},
		{"окно 0, а продление задано — ошибка",
			AuctionInput{AntiSnipeWindowSec: ip(0), AntiSnipeExtendSec: ip(60)},
			AuctionParams{}, "и окно, и время продления"},
		{"продление 0, а окно задано — ошибка",
			AuctionInput{AntiSnipeWindowSec: ip(60), AntiSnipeExtendSec: ip(0)},
			AuctionParams{}, "и окно, и время продления"},
		{"шаг 0", AuctionInput{Step: ip(0)}, AuctionParams{}, "шаг"},
		{"шаг отрицательный", AuctionInput{Step: ip(-5)}, AuctionParams{}, "шаг"},
		{"шаг больше максимума", AuctionInput{Step: ip(MaxStep + 1)}, AuctionParams{}, "шаг"},
		{"шаг ровно максимум", AuctionInput{Step: ip(MaxStep)}, AuctionParams{MaxStep, DefaultDurationSec, 120, 120}, ""},
		{"длительность 0", AuctionInput{DurationSec: i64(0)}, AuctionParams{}, "Длительность"},
		{"длительность меньше минуты", AuctionInput{DurationSec: i64(59)}, AuctionParams{}, "Длительность"},
		{"длительность ровно минута", AuctionInput{DurationSec: i64(60)}, AuctionParams{1, 60, 60, 120}, ""},
		{"длительность ровно 30 суток", AuctionInput{DurationSec: i64(MaxDurationSec)},
			AuctionParams{1, MaxDurationSec, 120, 120}, ""},
		{"длительность больше 30 суток", AuctionInput{DurationSec: i64(MaxDurationSec + 1)}, AuctionParams{}, "Длительность"},
		{"окно больше 24 часов", AuctionInput{DurationSec: i64(MaxDurationSec), AntiSnipeWindowSec: ip(MaxAntiSnipeSec + 1)},
			AuctionParams{}, "Окно продления"},
		{"продление больше 24 часов", AuctionInput{AntiSnipeExtendSec: ip(MaxAntiSnipeSec + 1)}, AuctionParams{}, "Время продления"},
		{"отрицательное окно", AuctionInput{AntiSnipeWindowSec: ip(-1)}, AuctionParams{}, "Окно продления"},
		{"отрицательное продление", AuctionInput{AntiSnipeExtendSec: ip(-1)}, AuctionParams{}, "Время продления"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, msg := tt.in.Resolve()
			if tt.wantErr == "" {
				if msg != "" {
					t.Fatalf("неожиданная ошибка: %s", msg)
				}
				if got != tt.want {
					t.Errorf("Resolve() = %+v, want %+v", got, tt.want)
				}
				return
			}
			if !strings.Contains(msg, tt.wantErr) {
				t.Errorf("ошибка %q не содержит %q", msg, tt.wantErr)
			}
		})
	}
}

func TestWithKeepsUntouchedFields(t *testing.T) {
	cur := AuctionParams{Step: 10, DurationSec: 3600, AntiSnipeWindowSec: 120, AntiSnipeExtendSec: 60}
	got := cur.With(AuctionInput{DurationSec: i64(100)})
	want := AuctionParams{Step: 10, DurationSec: 100, AntiSnipeWindowSec: 120, AntiSnipeExtendSec: 60}
	if got != want {
		t.Fatalf("With() = %+v, want %+v", got, want)
	}
	// сокращение длительности ниже окна продления ловит Validate
	if msg := got.Validate(); !strings.Contains(msg, "не может быть длиннее") {
		t.Errorf("ожидалась ошибка про окно, получено %q", msg)
	}
	if cur.With(AuctionInput{}) != cur {
		t.Error("пустые изменения не должны ничего менять")
	}
}

func TestFormatDuration(t *testing.T) {
	for sec, want := range map[int64]string{
		0: "0 с", 1: "1 с", 60: "1 мин", 90: "1 мин 30 с", 3600: "1 ч", 86400: "1 д",
		90061: "1 д 1 ч 1 мин 1 с", 30 * 86400: "30 д",
	} {
		if got := FormatDuration(sec); got != want {
			t.Errorf("FormatDuration(%d) = %q, want %q", sec, got, want)
		}
	}
}
