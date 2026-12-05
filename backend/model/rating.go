package model

// Причины изменения рейтинга (rating_changes.kind).
const (
	RatingDealCompleted = "deal_completed" // сделка состоялась
	RatingDealFailed    = "deal_failed"    // сорвал сделку (решение по жалобе «не вышел на связь»)
	RatingComplaint     = "complaint"      // подтверждённая жалоба
	RatingAdmin         = "admin"          // ручное изменение администратором
)

// RatingKindLabel — подпись причины для интерфейса.
func RatingKindLabel(kind string) string {
	switch kind {
	case RatingDealCompleted:
		return "Сделка состоялась"
	case RatingDealFailed:
		return "Сорванная сделка"
	case RatingComplaint:
		return "Подтверждённая жалоба"
	case RatingAdmin:
		return "Решение администратора"
	}
	return kind
}

// RatingChange — запись истории рейтинга. Время — мс Unix.
type RatingChange struct {
	ID          int64  `json:"id"`
	Delta       int    `json:"delta"`
	RatingAfter int    `json:"ratingAfter"`
	Kind        string `json:"kind"`
	KindLabel   string `json:"kindLabel"`
	Reason      string `json:"reason"`
	LotID       *int64 `json:"lotId,omitempty"`
	ComplaintID *int64 `json:"complaintId,omitempty"`
	ByAdmin     bool   `json:"byAdmin"`
	CreatedAt   int64  `json:"createdAt"`
}

// RatingInfo — рейтинг пользователя, правила и история (страница «Мой рейтинг», карточка в админке).
type RatingInfo struct {
	Rating       int            `json:"rating"`
	FreezeBelow  int            `json:"freezeBelow"` // ниже этого значения аккаунт замораживается
	DealReward   int            `json:"dealReward"`
	DealPenalty  int            `json:"dealPenalty"`
	Complaint    int            `json:"complaintPenalty"`
	Frozen       bool           `json:"frozen"`
	FrozenAuto   bool           `json:"frozenAuto"`
	FrozenUntil  *int64         `json:"frozenUntil,omitempty"`
	FrozenReason string         `json:"frozenReason,omitempty"`
	History      []RatingChange `json:"history"`
	Total        int            `json:"total"` // всего записей истории
}

// Статусы сделки.
const (
	DealPending   = "pending"   // ждёт подтверждения сторон
	DealCompleted = "completed" // состоялась
	DealFailed    = "failed"    // сорвана (по решению администратора)
	DealCancelled = "cancelled" // результат аукциона аннулирован
)

// DealAutoConfirmDays — через сколько суток сделка считается состоявшейся, если одна сторона её
// подтвердила, а вторая не подтвердила и не пожаловалась.
const DealAutoConfirmDays = 7

// DealState — сделка по лоту глазами одной из сторон.
type DealState struct {
	Status        string `json:"status"`
	MyConfirmed   bool   `json:"myConfirmed"`
	PeerConfirmed bool   `json:"peerConfirmed"`
	// AutoConfirmAt — когда сделка будет засчитана автоматически (одна сторона подтвердила; мс Unix)
	AutoConfirmAt *int64 `json:"autoConfirmAt,omitempty"`
	ClosedAt      *int64 `json:"closedAt,omitempty"`
}
