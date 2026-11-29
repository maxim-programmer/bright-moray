package db

import (
	"auction/model"
	"testing"
)

func TestModerationPolicyDecide(t *testing.T) {
	p := ModerationPolicy{MinAuctions: 3, MaxLotsPerHour: 5}
	tests := []struct {
		name             string
		p                ModerationPolicy
		role             string
		finished, recent int
		wantReason       string
		wantModerate     bool
	}{
		{"новичок без аукционов", p, model.RoleUser, 0, 0, ModerationNewUser, true},
		{"два аукциона из трёх", p, model.RoleUser, 2, 0, ModerationNewUser, true},
		{"ровно порог — уже не новичок", p, model.RoleUser, 3, 0, ModerationTrusted, false},
		{"четвёртый лот за час — ещё можно", p, model.RoleUser, 10, 3, ModerationTrusted, false},
		{"пятый лот за час — на проверку", p, model.RoleUser, 10, 4, ModerationBurst, true},
		{"шестой лот за час — на проверку", p, model.RoleUser, 10, 5, ModerationBurst, true},
		{"новичок важнее частоты", p, model.RoleUser, 0, 9, ModerationNewUser, true},
		{"администратор не модерируется", p, model.RoleAdmin, 0, 99, ModerationAdmin, false},
		{"порог новичка выключен", ModerationPolicy{MaxLotsPerHour: 5}, model.RoleUser, 0, 0, ModerationTrusted, false},
		{"лимит в час выключен", ModerationPolicy{MinAuctions: 3}, model.RoleUser, 10, 99, ModerationTrusted, false},
		{"оба выключены — модерации нет", ModerationPolicy{}, model.RoleUser, 0, 99, ModerationTrusted, false},
		{"лимит 1 — проверять каждый лот", ModerationPolicy{MaxLotsPerHour: 1}, model.RoleUser, 10, 0, ModerationBurst, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reason, moderate := tt.p.decide(tt.role, tt.finished, tt.recent)
			if reason != tt.wantReason || moderate != tt.wantModerate {
				t.Errorf("decide(%q, %d, %d) = (%q, %v), want (%q, %v)",
					tt.role, tt.finished, tt.recent, reason, moderate, tt.wantReason, tt.wantModerate)
			}
		})
	}
}

func TestSettingsValidateModeration(t *testing.T) {
	ok := model.Settings{
		MinBidStep: 1, MinDurationMinutes: 1, MaxDurationMinutes: 60, DefaultDurationMinutes: 30,
		ModerationMinAuctions: 3, ModerationLotsPerHour: 5,
	}
	if msg := ok.Validate(); msg != "" {
		t.Fatalf("валидные настройки отклонены: %s", msg)
	}
	for name, mut := range map[string]func(*model.Settings){
		"отрицательный порог":   func(s *model.Settings) { s.ModerationMinAuctions = -1 },
		"слишком большой порог": func(s *model.Settings) { s.ModerationMinAuctions = model.MaxSettingModerationAuctions + 1 },
		"отрицательный лимит":   func(s *model.Settings) { s.ModerationLotsPerHour = -1 },
		"слишком большой лимит": func(s *model.Settings) { s.ModerationLotsPerHour = model.MaxSettingModerationLots + 1 },
	} {
		s := ok
		mut(&s)
		if s.Validate() == "" {
			t.Errorf("%s: ожидалась ошибка валидации", name)
		}
	}
	zero := ok
	zero.ModerationMinAuctions, zero.ModerationLotsPerHour = 0, 0
	if msg := zero.Validate(); msg != "" {
		t.Errorf("нулевые значения допустимы (признаки выключены): %s", msg)
	}
}
