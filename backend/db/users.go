package db

import (
	"context"
	"time"

	"auction/model"
)

// У администратора, созданного через терминал, общежития может не быть (NULL).
const userCols = `id, username, password, name, COALESCE(dorm_id, 0), created_at, role, blocked_at IS NOT NULL, frozen_at IS NOT NULL`

func scanUser(row interface{ Scan(...any) error }) (model.User, error) {
	var u model.User
	var created time.Time
	err := row.Scan(&u.ID, &u.Username, &u.Password, &u.Name, &u.DormID, &created, &u.Role, &u.Blocked, &u.Frozen)
	u.CreatedAt = ms(created)
	return u, mapErr(err)
}

func (q *Queries) CreateUser(ctx context.Context, username, passwordHash, name string, dormID int16) (model.User, error) {
	return scanUser(q.db.QueryRowContext(ctx,
		`INSERT INTO users (username, password, name, dorm_id)
		 VALUES ($1, $2, $3, $4) RETURNING `+userCols,
		username, passwordHash, name, dormID))
}

// GetUserByUsername ищет без учёта регистра.
func (q *Queries) GetUserByUsername(ctx context.Context, username string) (model.User, error) {
	return scanUser(q.db.QueryRowContext(ctx,
		`SELECT `+userCols+` FROM users WHERE lower(username) = lower($1)`, username))
}

func (q *Queries) GetUserByID(ctx context.Context, id int64) (model.User, error) {
	return scanUser(q.db.QueryRowContext(ctx,
		`SELECT `+userCols+` FROM users WHERE id = $1`, id))
}

// GetPublicProfile возвращает только публичные сведения о пользователе, его
// статистику и опубликованные активные лоты.
func (q *Queries) GetPublicProfile(ctx context.Context, id int64) (model.PublicProfile, error) {
	var p model.PublicProfile
	err := q.db.QueryRowContext(ctx, `
		SELECT u.username, u.name, COALESCE(d.name, '')
		FROM users u LEFT JOIN dorms d ON d.id = u.dorm_id
		WHERE u.id = $1`, id).Scan(&p.Username, &p.Name, &p.Dorm)
	if err != nil {
		return p, mapErr(err)
	}

	s, err := q.GetUserStats(ctx, id)
	if err != nil {
		return p, err
	}
	p.Stats = model.PublicProfileStats{
		Participated: s.Participated,
		Lots:         s.Created,
		Won:          s.Won,
		Rating:       s.Rating,
		Complaints:   s.Complaints,
	}
	p.ActiveLots, err = q.ListLots(ctx, 0, model.LotFilter{AuthorID: id, Status: model.StatusActive, Sort: "new"}, 0, 0)
	if err != nil {
		return p, err
	}
	return p, nil
}

func (q *Queries) UpdateProfile(ctx context.Context, id int64, name string, dormID int16) (model.User, error) {
	return scanUser(q.db.QueryRowContext(ctx,
		`UPDATE users SET name = $1, dorm_id = $2 WHERE id = $3 RETURNING `+userCols,
		name, dormID, id))
}

func (q *Queries) ChangeUsername(ctx context.Context, id int64, newUsername string) (model.User, error) {
	return scanUser(q.db.QueryRowContext(ctx,
		`UPDATE users SET username = $1 WHERE id = $2 RETURNING `+userCols, newUsername, id))
}

// ChangePassword меняет хеш пароля и в той же транзакции отзывает все сессии пользователя:
// украденный refresh-токен не должен пережить смену пароля.
func (q *Queries) ChangePassword(ctx context.Context, id int64, passwordHash string) error {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `UPDATE users SET password = $1 WHERE id = $2`, passwordHash, id)
	if err != nil {
		return mapErr(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE refresh_tokens SET revoked_at = clock_timestamp(), revoked_reason = $2
		WHERE user_id = $1 AND revoked_at IS NULL`, id, RevokePasswordChange); err != nil {
		return err
	}
	return tx.Commit()
}
