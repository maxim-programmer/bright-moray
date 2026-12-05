package db

import (
	"auction/model"
	"context"
)

// Ключи таблицы settings. Параметры аукционов (шаг, длительность, продление) здесь больше не хранятся:
// их задаёт автор лота (миграция 008 удалила старые ключи).
const (
	keyModerationAuctions = "moderation_min_auctions"
	keyModerationLots     = "moderation_lots_per_hour"
	keyRatingStart        = "rating_start" // его же читает миграция 013 и INSERT в CreateUser
	keyRatingDealReward   = "rating_deal_reward"
	keyRatingDealPenalty  = "rating_deal_penalty"
	keyRatingComplaint    = "rating_complaint_penalty"
	keyRatingFreezeBelow  = "rating_freeze_below"
)

// settingFields — соответствие ключей таблицы полям настроек.
func settingFields(s *model.Settings) map[string]*int {
	return map[string]*int{
		keyModerationAuctions: &s.ModerationMinAuctions,
		keyModerationLots:     &s.ModerationLotsPerHour,
		keyRatingStart:        &s.RatingStart,
		keyRatingDealReward:   &s.RatingDealReward,
		keyRatingDealPenalty:  &s.RatingDealPenalty,
		keyRatingComplaint:    &s.RatingComplaintPenalty,
		keyRatingFreezeBelow:  &s.RatingFreezeBelow,
	}
}

// loadSettings читает настройки внутри транзакции или вне её: значения администратора поверх defaults.
func loadSettings(ctx context.Context, ex chatDB, defaults model.Settings) (model.Settings, error) {
	rows, err := ex.QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return defaults, err
	}
	defer rows.Close()
	s := defaults
	fields := settingFields(&s)
	for rows.Next() {
		var key string
		var v int64
		if err := rows.Scan(&key, &v); err != nil {
			return defaults, err
		}
		if dst, ok := fields[key]; ok {
			*dst = int(v)
		}
	}
	if err := rows.Err(); err != nil {
		return defaults, err
	}
	return s, nil
}

// GetSettings возвращает действующие настройки: значения администратора поверх defaults.
func (q *Queries) GetSettings(ctx context.Context, defaults model.Settings) (model.Settings, error) {
	return loadSettings(ctx, q.db, defaults)
}

// SaveSettings записывает все настройки и событие журнала в одной транзакции.
func (q *Queries) SaveSettings(ctx context.Context, adminID int64, s model.Settings, details map[string]any) error {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for key, v := range settingFields(&s) {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO settings (key, value, updated_by) VALUES ($1, $2, $3)
			 ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now(), updated_by = EXCLUDED.updated_by`,
			key, int64(*v), adminID); err != nil {
			return mapErr(err)
		}
	}
	if err := insertEvent(ctx, tx, EventInput{
		Type: model.EvSettingsUpdated, UserID: adminID, ActorID: adminID, ByAdmin: true, Details: details,
	}); err != nil {
		return err
	}
	return tx.Commit()
}
