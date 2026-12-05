package db

import (
	"auction/model"
	"context"
	"database/sql"
	"errors"
	"time"
)

// Восстановление доступа по одноразовым кодам. Коды генерирует обработчик (handler/recovery.go), сюда
// приходят только их SHA-256 хеши. Сброс пароля по коду в одной транзакции гасит код, меняет пароль,
// отзывает все refresh-токены и запоминает момент отзыва (tokens_valid_after): access-токены, выпущенные
// раньше, перестают приниматься сразу, не дожидаясь своих 15 минут.

var (
	// ErrBadRecoveryCode — кода нет, он чужой или уже использован.
	ErrBadRecoveryCode = errors.New("recovery code invalid")
	// ErrUserBlocked — код верный, но аккаунт заблокирован: пароль не меняется, код не тратится.
	ErrUserBlocked = errors.New("user blocked")
)

// RevokePasswordReset — причина отзыва сессий при восстановлении доступа (CHECK в миграции 015).
const RevokePasswordReset = "password_reset"

// TokensCutoff — момент отзыва сессий для tokens_valid_after. Берётся по часам приложения (они же ставят iat
// токенам) и округляется вниз до секунды, как iat: токен этого же устройства, выпущенный сразу после смены
// пароля, остаётся годным, а все выпущенные раньше — нет.
func TokensCutoff() time.Time { return time.Now().Truncate(time.Second) }

// Access — то, что проверяется по БД при каждом запросе с access-токеном.
type Access struct {
	Role       string
	Blocked    bool
	ValidAfter time.Time // нулевое — сессии не отзывались
}

// Stale: токен выпущен до последнего отзыва сессий (смена или восстановление пароля, «выйти везде»).
func (a Access) Stale(issuedAt time.Time) bool {
	return !a.ValidAfter.IsZero() && issuedAt.Before(a.ValidAfter)
}

func insertRecoveryCodes(ctx context.Context, tx *sql.Tx, uid int64, hashes [][]byte) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM recovery_codes WHERE user_id = $1`, uid); err != nil {
		return err
	}
	for _, h := range hashes {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO recovery_codes (user_id, code_hash) VALUES ($1, $2)`, uid, h); err != nil {
			return mapErr(err)
		}
	}
	return nil
}

// RegisterUser создаёт пользователя (как CreateUser) вместе с его кодами восстановления — в одной транзакции:
// аккаунта без кодов, которые пользователь уже увидел на экране, не бывает.
func (q *Queries) RegisterUser(ctx context.Context, username, passwordHash, name string, dormID int16, codeHashes [][]byte) (model.User, error) {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return model.User{}, err
	}
	defer tx.Rollback()
	u, err := scanUser(tx.QueryRowContext(ctx,
		`INSERT INTO users AS u (username, password, name, dorm_id, rating)
		 VALUES ($1, $2, $3, $4, COALESCE((SELECT value FROM settings WHERE key = '`+keyRatingStart+`'), $5)::integer)
		 RETURNING `+userCols,
		username, passwordHash, name, dormID, model.DefaultRatingStart))
	if err != nil {
		return u, err
	}
	if err := insertRecoveryCodes(ctx, tx, u.ID, codeHashes); err != nil {
		return model.User{}, err
	}
	return u, tx.Commit()
}

// ReplaceRecoveryCodes выпускает новый набор кодов: старые (и неиспользованные) перестают действовать.
func (q *Queries) ReplaceRecoveryCodes(ctx context.Context, uid int64, codeHashes [][]byte) (model.RecoveryStatus, error) {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return model.RecoveryStatus{}, err
	}
	defer tx.Rollback()
	if err := insertRecoveryCodes(ctx, tx, uid, codeHashes); err != nil {
		return model.RecoveryStatus{}, err
	}
	if err := insertEvent(ctx, tx, EventInput{
		Type: model.EvUserRecoveryCodes, UserID: uid, ActorID: uid, Details: map[string]any{"count": len(codeHashes)},
	}); err != nil {
		return model.RecoveryStatus{}, err
	}
	st, err := recoveryStatus(ctx, tx, uid)
	if err != nil {
		return st, err
	}
	return st, tx.Commit()
}

func recoveryStatus(ctx context.Context, ex chatDB, uid int64) (model.RecoveryStatus, error) {
	var st model.RecoveryStatus
	var issued sql.NullTime
	err := ex.QueryRowContext(ctx, `
		SELECT COUNT(*), COUNT(*) FILTER (WHERE used_at IS NULL), MAX(created_at)
		FROM recovery_codes WHERE user_id = $1`, uid).Scan(&st.Total, &st.Remaining, &issued)
	if err != nil {
		return st, err
	}
	if issued.Valid {
		v := ms(issued.Time)
		st.IssuedAt = &v
	}
	return st, nil
}

// RecoveryStatus — сколько кодов у пользователя осталось.
func (q *Queries) RecoveryStatus(ctx context.Context, uid int64) (model.RecoveryStatus, error) {
	return recoveryStatus(ctx, q.db, uid)
}

// PasswordReset — итог восстановления доступа.
type PasswordReset struct {
	User      model.User
	Remaining int   // неиспользованных кодов осталось
	Revoked   int64 // отозвано сессий (refresh-токенов)
}

// ResetPasswordByCode меняет пароль пользователя username по коду восстановления. Ошибки: ErrNotFound —
// пользователя нет; ErrBadRecoveryCode — код не подошёл; ErrUserBlocked — аккаунт заблокирован
// (в res.User.ID — его id, код не тратится). Обработчик не различает первые две для клиента.
func (q *Queries) ResetPasswordByCode(ctx context.Context, username string, codeHash []byte, passwordHash string, cutoff time.Time, ip string) (PasswordReset, error) {
	var res PasswordReset
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback()

	var uid int64
	var blocked bool
	if err := tx.QueryRowContext(ctx,
		`SELECT id, blocked_at IS NOT NULL FROM users WHERE lower(username) = lower($1) FOR UPDATE`, username).
		Scan(&uid, &blocked); err != nil {
		return res, mapErr(err)
	}
	used, err := tx.ExecContext(ctx, `
		UPDATE recovery_codes SET used_at = clock_timestamp()
		WHERE user_id = $1 AND code_hash = $2 AND used_at IS NULL`, uid, codeHash)
	if err != nil {
		return res, err
	}
	if n, _ := used.RowsAffected(); n == 0 {
		return res, ErrBadRecoveryCode
	}
	if blocked { // откат: код остаётся неиспользованным
		res.User.ID = uid
		return res, ErrUserBlocked
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE users SET password = $2, tokens_valid_after = $3 WHERE id = $1`, uid, passwordHash, cutoff); err != nil {
		return res, mapErr(err)
	}
	revoked, err := tx.ExecContext(ctx, `
		UPDATE refresh_tokens SET revoked_at = clock_timestamp(), revoked_reason = $2
		WHERE user_id = $1 AND revoked_at IS NULL`, uid, RevokePasswordReset)
	if err != nil {
		return res, err
	}
	res.Revoked, _ = revoked.RowsAffected()
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM recovery_codes WHERE user_id = $1 AND used_at IS NULL`, uid).Scan(&res.Remaining); err != nil {
		return res, err
	}
	if err := insertEvent(ctx, tx, EventInput{
		Type: model.EvUserPasswordReset, UserID: uid, ActorID: uid,
		Details: map[string]any{"ip": ip, "remainingCodes": res.Remaining, "sessionsRevoked": res.Revoked},
	}); err != nil {
		return res, err
	}
	if res.User, err = scanUser(tx.QueryRowContext(ctx, `SELECT `+userCols+` FROM users u WHERE id = $1`, uid)); err != nil {
		return res, err
	}
	return res, tx.Commit()
}
