package handler

import (
	"auction/model"
	"bytes"
	"regexp"
	"testing"
)

func TestNewRecoveryCodes(t *testing.T) {
	codes, hashes, err := newRecoveryCodes()
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != model.RecoveryCodesCount || len(hashes) != len(codes) {
		t.Fatalf("кодов %d, хешей %d", len(codes), len(hashes))
	}
	format := regexp.MustCompile(`^[A-HJ-NP-Z2-9]{4}-[A-HJ-NP-Z2-9]{4}-[A-HJ-NP-Z2-9]{4}$`)
	seen := map[string]bool{}
	for i, c := range codes {
		if !format.MatchString(c) {
			t.Errorf("формат кода: %q", c)
		}
		if seen[c] {
			t.Errorf("повтор кода: %q", c)
		}
		seen[c] = true
		if len(hashes[i]) != 32 || !bytes.Equal(hashes[i], recoveryHash(c)) {
			t.Errorf("хеш кода %q", c)
		}
	}
}

func TestRecoveryCodeNormalization(t *testing.T) {
	const code = "ABCD-EFGH-JK23"
	for _, typed := range []string{"abcd-efgh-jk23", " ABCD EFGH JK23 ", "abcdefghjk23"} {
		if normalizeRecoveryCode(typed) != "ABCDEFGHJK23" {
			t.Errorf("нормализация %q: %q", typed, normalizeRecoveryCode(typed))
		}
		if !bytes.Equal(recoveryHash(typed), recoveryHash(code)) {
			t.Errorf("хеш %q не совпал с хешем %q", typed, code)
		}
	}
	if bytes.Equal(recoveryHash("ABCD-EFGH-JK24"), recoveryHash(code)) {
		t.Error("разные коды дали один хеш")
	}
	if len(recoveryAlphabet) != 32 {
		t.Errorf("алфавит: %d символов, нужно 32", len(recoveryAlphabet))
	}
}
