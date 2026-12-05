package model

import "encoding/json"

// AdminUser — пользователь глазами администратора.
type AdminUser struct {
	User
	IsBlocked     bool   `json:"blocked"`
	BlockedAt     *int64 `json:"blockedAt"`
	BlockedReason string `json:"blockedReason,omitempty"`
	BlockedBy     *int64 `json:"blockedBy,omitempty"`
	FrozenAt      *int64 `json:"frozenAt"`
	FrozenReason  string `json:"frozenReason,omitempty"`
	FrozenBy      *int64 `json:"frozenBy,omitempty"`
	FrozenAuto    bool   `json:"frozenAuto"` // заморожен автоматически из-за низкого рейтинга
	LotsCount     int    `json:"lotsCount"`
	BidsCount     int    `json:"bidsCount"`
	LastActivity  *int64 `json:"lastActivity"`
}

// UserFilter — фильтр списка пользователей в админ-панели.
type UserFilter struct {
	Q       string // ID, имя или никнейм
	Role    string // user | admin | ""
	Blocked string // "true" | "false" | ""
	Frozen  string // "true" | "false" | "auto" (заморожены автоматически) | ""
}

// UserBid — ставка пользователя вместе с лотом (для истории ставок пользователя).
type UserBid struct {
	ID        int64  `json:"id"`
	LotID     int64  `json:"lotId"`
	LotTitle  string `json:"lotTitle"`
	LotStatus string `json:"lotStatus"`
	Amount    int    `json:"amount"`
	CreatedAt int64  `json:"createdAt"`
	Leading   bool   `json:"leading"` // эта ставка сейчас лидирует (или выиграла)
}

// Event — запись журнала событий.
type Event struct {
	ID            int64           `json:"id"`
	CreatedAt     int64           `json:"createdAt"`
	Type          string          `json:"type"`
	Label         string          `json:"label"`
	UserID        *int64          `json:"userId"`
	Username      string          `json:"username,omitempty"`
	ActorID       *int64          `json:"actorId"`
	ActorUsername string          `json:"actorUsername,omitempty"`
	ByAdmin       bool            `json:"byAdmin"`
	LotID         *int64          `json:"lotId"`
	Details       json.RawMessage `json:"details"`
}

// EventFilter — фильтр журнала. Нулевые значения не ограничивают выборку.
type EventFilter struct {
	UserID  int64 // события, где пользователь — субъект или исполнитель
	LotID   int64
	Type    string // точный тип или префикс до точки, например "lot."
	ByAdmin bool   // только действия администраторов
	From    int64  // мс Unix, включительно
	To      int64  // мс Unix, не включая
	// ExcludeTypes — типы, которые нужно скрыть (например, ставки в истории изменений лота).
	ExcludeTypes []string
}

// Settings — системные настройки, которыми управляет администратор.
//
// Параметры самих аукционов (шаг ставки, длительность, правила продления) здесь не хранятся:
// их задаёт автор лота при создании, см. AuctionParams.
type Settings struct {
	// Модерация новых лотов. Лот уходит на проверку, только если автор — новичок или подозрительно
	// активен; остальные лоты публикуются сразу. Администратор модерации не подвергается.
	ModerationMinAuctions int `json:"moderationMinAuctions"` // новичок: проведено (завершено) аукционов меньше N; 0 — признак выключен
	ModerationLotsPerHour int `json:"moderationLotsPerHour"` // K-й и каждый следующий лот за час (считая новый) — на проверку; 0 — признак выключен

	// Рейтинг. Начисляется за состоявшиеся сделки, списывается за сорванные и за подтверждённые жалобы.
	// Опустился ниже порога — аккаунт замораживается автоматически, срок назначает администратор.
	RatingStart            int `json:"ratingStart"`            // стартовый буфер нового пользователя
	RatingDealReward       int `json:"ratingDealReward"`       // + обеим сторонам за состоявшуюся сделку
	RatingDealPenalty      int `json:"ratingDealPenalty"`      // − сорвавшему сделку
	RatingComplaintPenalty int `json:"ratingComplaintPenalty"` // − за подтверждённую жалобу
	RatingFreezeBelow      int `json:"ratingFreezeBelow"`      // рейтинг ниже — автозаморозка
}

// Границы значений настроек.
const (
	MaxSettingModerationAuctions = 100_000
	MaxSettingModerationLots     = 1_000
	DefaultModerationMinAuctions = 3
	DefaultModerationLotsPerHour = 5

	MaxSettingRating              = 1_000
	MaxSettingRatingStep          = 100
	DefaultRatingStart            = 10 // совпадает с DEFAULT колонки users.rating (миграция 013)
	DefaultRatingDealReward       = 2
	DefaultRatingDealPenalty      = 5
	DefaultRatingComplaintPenalty = 3
	DefaultRatingFreezeBelow      = 0
)

// DefaultSettings — значения, действующие, пока администратор их не менял.
func DefaultSettings() Settings {
	return Settings{
		ModerationMinAuctions:  DefaultModerationMinAuctions,
		ModerationLotsPerHour:  DefaultModerationLotsPerHour,
		RatingStart:            DefaultRatingStart,
		RatingDealReward:       DefaultRatingDealReward,
		RatingDealPenalty:      DefaultRatingDealPenalty,
		RatingComplaintPenalty: DefaultRatingComplaintPenalty,
		RatingFreezeBelow:      DefaultRatingFreezeBelow,
	}
}

// Validate проверяет согласованность настроек; возвращает текст ошибки или "".
func (s Settings) Validate() string {
	switch {
	case s.ModerationMinAuctions < 0 || s.ModerationMinAuctions > MaxSettingModerationAuctions:
		return "Модерация новичков: число аукционов от 0 до 100 000"
	case s.ModerationLotsPerHour < 0 || s.ModerationLotsPerHour > MaxSettingModerationLots:
		return "Модерация при частом создании: число лотов за час от 0 до 1 000"
	case s.RatingStart < 0 || s.RatingStart > MaxSettingRating:
		return "Стартовый рейтинг: от 0 до 1 000"
	case s.RatingDealReward < 0 || s.RatingDealReward > MaxSettingRatingStep:
		return "Начисление за сделку: от 0 до 100"
	case s.RatingDealPenalty < 0 || s.RatingDealPenalty > MaxSettingRatingStep:
		return "Списание за сорванную сделку: от 0 до 100"
	case s.RatingComplaintPenalty < 0 || s.RatingComplaintPenalty > MaxSettingRatingStep:
		return "Списание за подтверждённую жалобу: от 0 до 100"
	case s.RatingFreezeBelow < -MaxSettingRating || s.RatingFreezeBelow > MaxSettingRating:
		return "Порог заморозки: от −1 000 до 1 000"
	case s.RatingFreezeBelow > s.RatingStart:
		return "Порог заморозки не может быть выше стартового рейтинга: новые пользователи замораживались бы сразу"
	}
	return ""
}

// StatsFilter — период статистики (мс Unix; 0 — без границы).
type StatsFilter struct {
	From int64
	To   int64
}

// CategoryStat — востребованность категории.
type CategoryStat struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Lots int    `json:"lots"`
	Bids int    `json:"bids"`
}

// UserActivityStat — строка рейтинга самых активных пользователей.
type UserActivityStat struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Lots     int    `json:"lots"`
	Bids     int    `json:"bids"`
	Score    int    `json:"score"` // lots + bids
}

// OverallStats — общая статистика системы.
type OverallStats struct {
	From                int64              `json:"from"`
	To                  int64              `json:"to"`
	UsersTotal          int                `json:"usersTotal"`      // всего зарегистрировано на конец периода
	UsersRegistered     int                `json:"usersRegistered"` // зарегистрировалось за период
	UsersActive         int                `json:"usersActive"`     // что-то делали в системе за период
	UsersBlocked        int                `json:"usersBlocked"`
	LotsCreated         int                `json:"lotsCreated"`
	LotsPending         int                `json:"lotsPending"`
	AuctionsActive      int                `json:"auctionsActive"`
	AuctionsFinished    int                `json:"auctionsFinished"`
	AuctionsCancelled   int                `json:"auctionsCancelled"`
	BidsTotal           int                `json:"bidsTotal"`
	AvgBidsPerAuction   float64            `json:"avgBidsPerAuction"`
	TopCategories       []CategoryStat     `json:"topCategories"`
	TopUsers            []UserActivityStat `json:"topUsers"`
	ActiveWindowDefault bool               `json:"activeWindowDefault"` // период не задан: активность считалась за 30 суток
}

// UserStats — статистика одного пользователя за период.
type UserStats struct {
	UserID       int64  `json:"userId"`
	From         int64  `json:"from"`
	To           int64  `json:"to"`
	LotsCreated  int    `json:"lotsCreated"`
	BidsPlaced   int    `json:"bidsPlaced"`
	Participated int    `json:"participated"` // в скольких аукционах делал ставки
	Won          int    `json:"won"`
	Sold         int    `json:"sold"`
	SpentTotal   int64  `json:"spentTotal"`  // сумма выигранных лотов
	EarnedTotal  int64  `json:"earnedTotal"` // сумма проданных лотов
	Events       int    `json:"events"`
	RegisteredAt int64  `json:"registeredAt"`
	LastActivity *int64 `json:"lastActivity"`
}

// AuctionDetail — подробности аукциона для администратора.
type AuctionDetail struct {
	Lot        Lot        `json:"lot"`
	Bids       []Bid      `json:"bids"`
	Author     *PublicRef `json:"author"`
	Winner     *PublicRef `json:"winner"`     // nil — ставок нет
	FinalPrice *int       `json:"finalPrice"` // nil — ставок нет
	Closed     bool       `json:"closed"`     // торги завершены или отменены
}

// PublicRef — краткие сведения о пользователе (администратору нужны для споров).
type PublicRef struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
}
