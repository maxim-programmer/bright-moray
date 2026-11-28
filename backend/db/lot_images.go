package db

import (
	"context"
	"database/sql"
	"errors"

	"auction/model"
)

// Фото лота хранятся в таблице lot_images (путь к файлу, путь к миниатюре, порядок).
// Главное фото (position = 0) дублируется в lots.image / lots.image_thumb: каталог и списки
// читают его оттуда без JOIN. Всё, что меняет фото, обновляет обе таблицы в одной транзакции.

// rowsQuerier — то, что умеют и *sql.DB, и *sql.Tx.
type rowsQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// lotImages возвращает фото лота по порядку.
func lotImages(ctx context.Context, qr rowsQuerier, lotID int64) ([]model.LotImage, error) {
	rows, err := qr.QueryContext(ctx,
		`SELECT id, path, thumb_path FROM lot_images WHERE lot_id = $1 ORDER BY position, id`, lotID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := make([]model.LotImage, 0, model.MaxLotImages)
	for rows.Next() {
		var im model.LotImage
		if err := rows.Scan(&im.ID, &im.URL, &im.Thumb); err != nil {
			return nil, err
		}
		list = append(list, im)
	}
	return list, rows.Err()
}

// LotImages возвращает фото лота по порядку. Для лота без записей в lot_images
// (создан в обход приложения) это его главное фото из таблицы lots.
func (q *Queries) LotImages(ctx context.Context, lotID int64) ([]model.LotImage, error) {
	list, err := lotImages(ctx, q.db, lotID)
	if err != nil || len(list) > 0 {
		return list, err
	}
	var im model.LotImage
	err = q.db.QueryRowContext(ctx,
		`SELECT image, COALESCE(NULLIF(image_thumb, ''), image) FROM lots WHERE id = $1`, lotID).Scan(&im.URL, &im.Thumb)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return []model.LotImage{im}, nil
}

// imageInUse: файл уже прикреплён к какому-то лоту (как фото или как миниатюра).
func imageInUse(ctx context.Context, tx *sql.Tx, im model.LotImage) (bool, error) {
	var used bool
	err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM lot_images
			WHERE path IN ($1, $2) OR thumb_path IN ($1, $2)
		)`, im.URL, im.Thumb).Scan(&used)
	return used, err
}

var errImageInUse = model.Errf(409, "image_in_use", "Эта картинка уже используется в другом лоте")

// insertImages добавляет фото лота с позициями от first. Файл, уже занятый другим лотом,
// не принимается: иначе удаление фото в одном лоте стёрло бы картинку в другом.
func insertImages(ctx context.Context, tx *sql.Tx, lotID int64, first int, imgs []model.LotImage) error {
	for i, im := range imgs {
		used, err := imageInUse(ctx, tx, im)
		if err != nil {
			return err
		}
		if used {
			return errImageInUse
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO lot_images (lot_id, path, thumb_path, position) VALUES ($1, $2, $3, $4)`,
			lotID, im.URL, im.Thumb, first+i); err != nil {
			return mapErr(err)
		}
	}
	return nil
}

// Unreferenced оставляет из imgs только те файлы, на которые не ссылается ни один лот, —
// их можно безопасно удалить с диска. При ошибке БД файл считается нужным: лишний файл
// на диске лучше потерянной картинки.
func (q *Queries) Unreferenced(ctx context.Context, imgs []model.LotImage) []model.LotImage {
	var free []model.LotImage
	for _, im := range imgs {
		var used bool
		err := q.db.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM lot_images
				WHERE path IN ($1, $2) OR thumb_path IN ($1, $2)
			)`, im.URL, im.Thumb).Scan(&used)
		if err == nil && !used {
			free = append(free, im)
		}
	}
	return free
}

// SetImagesResult — итог SetLotImages.
type SetImagesResult struct {
	Lot         model.Lot
	Changed     bool             // false — присланный список совпал с текущим, ничего не менялось
	Removed     []model.LotImage // удалённые фото: их файлы больше не нужны
	PrevStatus  string
	Resubmitted bool // лот вернулся на модерацию (был одобрен или отклонён)
}

// SetLotImages заменяет набор фото лота списком want (порядок важен, первое — главное).
//
// Менять фото можно, пока аукцион не начался: pending, rejected и approved. Для лота в статусе
// approved или rejected любое изменение возвращает его на модерацию (pending); у approved
// при этом сбрасывается запланированный старт. Если список не изменился, лот не трогаем.
//
// Элементы want: для уже прикреплённых фото достаточно URL, для новых нужны URL и Thumb.
// Проверки статуса, автора и сама запись идут в одной транзакции под блокировкой лота, поэтому
// планировщик не успеет запустить аукцион между проверкой и записью.
func (q *Queries) SetLotImages(ctx context.Context, userID, lotID int64, want []model.LotImage) (SetImagesResult, error) {
	var res SetImagesResult
	if len(want) < 1 || len(want) > model.MaxLotImages {
		return res, model.Errf(400, "validation", "Нужно от 1 до %d фото", model.MaxLotImages)
	}
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback()

	l, err := lockLot(ctx, tx, lotID)
	if err != nil {
		return res, err
	}
	if l.Author != userID {
		// чужой неопубликованный лот для остальных «не существует»
		public := !l.Hidden && (l.Status == model.StatusActive || l.Status == model.StatusFinished || l.Status == model.StatusCancelled)
		if !public {
			return res, ErrNotFound
		}
		return res, model.Errf(403, "forbidden", "Менять фото может только автор лота")
	}
	switch l.Status {
	case model.StatusPending, model.StatusApproved, model.StatusRejected:
	default:
		return res, model.Errf(409, "locked", "Фото нельзя менять: аукцион уже начался или завершён")
	}
	res.PrevStatus = l.Status

	cur, err := lotImages(ctx, tx, lotID)
	if err != nil {
		return res, err
	}
	if len(cur) == 0 {
		// у лота нет записей в lot_images (создан в обход приложения): главное фото берём из самого лота
		var im model.LotImage
		if err := tx.QueryRowContext(ctx,
			`SELECT image, COALESCE(NULLIF(image_thumb, ''), image) FROM lots WHERE id = $1`, lotID).Scan(&im.URL, &im.Thumb); err != nil {
			return res, err
		}
		if err := tx.QueryRowContext(ctx,
			`INSERT INTO lot_images (lot_id, path, thumb_path, position) VALUES ($1, $2, $3, 0) RETURNING id`,
			lotID, im.URL, im.Thumb).Scan(&im.ID); err != nil {
			return res, err
		}
		cur = []model.LotImage{im}
	}
	byURL := make(map[string]model.LotImage, len(cur))
	for _, c := range cur {
		byURL[c.URL] = c
	}

	// итоговый набор: прикреплённые фото берём из БД (там их миниатюры), новые — как прислали
	final := make([]model.LotImage, 0, len(want))
	seen := make(map[string]bool, len(want))
	added := 0
	for _, w := range want {
		if seen[w.URL] {
			return res, model.Errf(400, "validation", "Одно и то же фото указано дважды")
		}
		seen[w.URL] = true
		if c, ok := byURL[w.URL]; ok {
			final = append(final, c)
			continue
		}
		if w.Thumb == "" {
			return res, model.Errf(400, "validation", "Фото не найдено, загрузите его заново")
		}
		final = append(final, w)
		added++
	}

	changed := len(final) != len(cur)
	for i := 0; !changed && i < len(final); i++ {
		changed = final[i].URL != cur[i].URL
	}
	if !changed {
		tx.Rollback()
		res.Lot, err = q.GetLot(ctx, userID, lotID)
		return res, err
	}

	keep := make(map[int64]bool, len(final))
	for _, f := range final {
		if f.ID != 0 {
			keep[f.ID] = true
		}
	}
	for _, c := range cur {
		if keep[c.ID] {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM lot_images WHERE id = $1`, c.ID); err != nil {
			return res, err
		}
		res.Removed = append(res.Removed, c)
	}
	// позиции уникальны в рамках лота, но проверка отложена до коммита (см. миграцию 007),
	// поэтому порядок записи не важен
	for i, f := range final {
		if f.ID != 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE lot_images SET position = $2 WHERE id = $1`, f.ID, i); err != nil {
				return res, err
			}
			continue
		}
		if err := insertImages(ctx, tx, lotID, i, []model.LotImage{f}); err != nil {
			return res, err
		}
	}

	set := `image = $2, image_thumb = $3`
	args := []any{lotID, final[0].URL, final[0].Thumb}
	if l.Status != model.StatusPending {
		// одобренный или отклонённый лот уходит на повторную проверку; запланированный старт
		// сбрасывается, срок снова считается от создания (как у новой заявки), решение модератора стирается
		res.Resubmitted = true
		set += `, status = 'pending', starts_at = NULL,
			ends_at = created_at + make_interval(secs => $4::float8),
			moderation_reason = NULL, moderated_by = NULL, moderated_at = NULL`
		args = append(args, float64(l.Duration))
	}
	if _, err := tx.ExecContext(ctx, `UPDATE lots SET `+set+` WHERE id = $1`, args...); err != nil {
		return res, err
	}

	details := map[string]any{
		"title":          l.Title,
		"total":          len(final),
		"added":          added,
		"removed":        len(res.Removed),
		"previousStatus": l.Status,
	}
	if res.Resubmitted {
		details["status"] = model.StatusPending
	}
	if err := insertEvent(ctx, tx, EventInput{
		Type: model.EvLotImages, UserID: userID, ActorID: userID, LotID: lotID, Details: details,
	}); err != nil {
		return res, err
	}
	if err := tx.Commit(); err != nil {
		return res, err
	}
	res.Changed = true
	res.Lot, err = q.GetLot(ctx, userID, lotID)
	return res, err
}
