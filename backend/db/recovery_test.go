package db

import (
	"context"
	"crypto/sha256"
	"fmt"
	"testing"
	"time"
)

func testCodeHash(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

func TestResetPasswordByCode(t *testing.T) {
	q, ctx := testQueries(t), context.Background()
	username := fmt.Sprintf("rec%d", time.Now().UnixNano())
	hashes := [][]byte{testCodeHash("first"), testCodeHash("second")}
	u, err := q.RegisterUser(ctx, username, "old-hash", "Тест", 9001, hashes)
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := q.RecoveryStatus(ctx, u.ID); st.Total != 2 || st.Remaining != 2 || st.IssuedAt == nil {
		t.Fatalf("коды после регистрации: %+v", st)
	}
	if _, err := q.CreateSession(ctx, u.ID, testCodeHash("refresh"), time.Hour, 24*time.Hour); err != nil {
		t.Fatal(err)
	}

	if _, err := q.ResetPasswordByCode(ctx, username, testCodeHash("wrong"), "new-hash", TokensCutoff(), "ip"); err != ErrBadRecoveryCode {
		t.Fatalf("чужой код: %v", err)
	}
	if _, err := q.ResetPasswordByCode(ctx, "нет_такого_"+username, hashes[0], "new-hash", TokensCutoff(), "ip"); err != ErrNotFound {
		t.Fatalf("нет пользователя: %v", err)
	}

	cutoff := TokensCutoff()
	res, err := q.ResetPasswordByCode(ctx, username, hashes[0], "new-hash", cutoff, "ip")
	if err != nil {
		t.Fatal(err)
	}
	if res.Remaining != 1 || res.Revoked != 1 || res.User.Password != "new-hash" {
		t.Fatalf("итог сброса: remaining %d, revoked %d, password %q", res.Remaining, res.Revoked, res.User.Password)
	}
	if _, err := q.UserIDByActiveRefreshHash(ctx, testCodeHash("refresh")); err != ErrNotFound {
		t.Errorf("старая сессия жива: %v", err)
	}
	acc, err := q.UserAccess(ctx, u.ID)
	if err != nil || !acc.Stale(cutoff.Add(-time.Second)) || acc.Stale(cutoff) {
		t.Errorf("отзыв access-токенов: %+v, %v", acc, err)
	}
	// код одноразовый
	if _, err := q.ResetPasswordByCode(ctx, username, hashes[0], "x", TokensCutoff(), "ip"); err != ErrBadRecoveryCode {
		t.Fatalf("повтор кода: %v", err)
	}

	// заблокированному пароль не меняется, код не тратится
	if _, err := q.db.ExecContext(ctx, `UPDATE users SET blocked_at = now() WHERE id = $1`, u.ID); err != nil {
		t.Fatal(err)
	}
	if r, err := q.ResetPasswordByCode(ctx, username, hashes[1], "blocked-hash", TokensCutoff(), "ip"); err != ErrUserBlocked || r.User.ID != u.ID {
		t.Fatalf("заблокированный: %v", err)
	}
	if st, _ := q.RecoveryStatus(ctx, u.ID); st.Remaining != 1 {
		t.Errorf("код заблокированного потрачен: %+v", st)
	}

	// новый набор заменяет старый целиком
	st, err := q.ReplaceRecoveryCodes(ctx, u.ID, [][]byte{testCodeHash("third")})
	if err != nil || st.Total != 1 || st.Remaining != 1 {
		t.Fatalf("перевыпуск: %+v, %v", st, err)
	}
}
