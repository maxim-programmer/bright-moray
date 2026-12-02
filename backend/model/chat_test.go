package model

import (
	"strings"
	"testing"
)

func TestNormalizeChatBody(t *testing.T) {
	long := strings.Repeat("я", ChatMaxBodyRunes)
	tests := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{"обычный текст", "Привет!", "Привет!", false},
		{"пробелы по краям", "  привет \n", "привет", false},
		{"перевод строки сохраняется", "a\r\nb", "a\nb", false},
		{"управляющие символы убираются", "a\x00b\x07c", "abc", false},
		{"пустое", "", "", true},
		{"только пробелы", " \n\t ", "", true},
		{"только управляющие", "\x00\x01", "", true},
		{"ровно предел", long, long, false},
		{"длиннее предела", long + "я", "", true},
		{"предел считается в символах, а не в байтах", strings.Repeat("😀", ChatMaxBodyRunes), strings.Repeat("😀", ChatMaxBodyRunes), false},
		{"битый UTF-8", "a\xffb", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NormalizeChatBody(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("NormalizeChatBody(%q): err = %v, wantErr %v", tt.in, err, tt.wantErr)
			}
			if err == nil && got != tt.want {
				t.Errorf("NormalizeChatBody(%q) = %q, want %q", tt.in, got, tt.want)
			}
			if err != nil && (err.Status != 400 || err.Code != "validation") {
				t.Errorf("ошибка валидации: %d %s, ожидалось 400 validation", err.Status, err.Code)
			}
		})
	}
}
