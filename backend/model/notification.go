package model

// Типы уведомлений.
const (
	NoteOutbid          = "outbid"           // вашу ставку перебили
	NoteExtended        = "auction_extended" // аукцион продлён антиснайпом
	NoteWon             = "auction_won"      // вы победили в аукционе
	NoteLotSold         = "lot_sold"         // ваш лот продан
	NoteLotUnsold       = "lot_unsold"       // ваш лот завершён без ставок
	NoteLotApproved     = "lot_approved"     // лот одобрен администратором
	NoteLotRejected     = "lot_rejected"     // лот отклонён (с причиной)
	NoteDealConfirmed   = "deal_confirmed"   // вторая сторона подтвердила сделку / сделка состоялась
	NoteComplaintResult = "complaint_result" // жалоба рассмотрена (подавшему и тому, на кого жаловались)
	NoteRatingChanged   = "rating_changed"   // изменился рейтинг
	NoteAccountFrozen   = "account_frozen"   // аккаунт заморожен
	NoteAccountUnfrozen = "account_unfrozen" // заморозка снята
)

// NotificationType — тип уведомления для настроек: подпись и признак «нельзя отключить».
type NotificationType struct {
	Type      string `json:"type"`
	Label     string `json:"label"`
	Mandatory bool   `json:"mandatory"` // важное для аккаунта: приходит всегда
}

// NotificationTypes — все типы в порядке показа в настройках.
var NotificationTypes = []NotificationType{
	{NoteOutbid, "Вашу ставку перебили", false},
	{NoteExtended, "Аукцион продлён из-за поздней ставки", false},
	{NoteWon, "Вы победили в аукционе", false},
	{NoteLotSold, "Ваш лот продан", false},
	{NoteLotUnsold, "Ваш лот завершён без ставок", false},
	{NoteLotApproved, "Лот одобрен", false},
	{NoteLotRejected, "Лот отклонён", false},
	{NoteDealConfirmed, "Подтверждение сделки", false},
	{NoteComplaintResult, "Результат рассмотрения жалобы", false},
	{NoteRatingChanged, "Изменение рейтинга", false},
	{NoteAccountFrozen, "Заморозка аккаунта", true},
	{NoteAccountUnfrozen, "Снятие заморозки", true},
}

// NotificationTypeInfo возвращает описание типа (ok = false — такого типа нет).
func NotificationTypeInfo(t string) (NotificationType, bool) {
	for _, nt := range NotificationTypes {
		if nt.Type == t {
			return nt, true
		}
	}
	return NotificationType{}, false
}

// Notification — уведомление пользователя. Время — мс Unix.
type Notification struct {
	ID          int64  `json:"id"`
	UserID      int64  `json:"-"`
	Type        string `json:"type"`
	Title       string `json:"title"`
	Body        string `json:"body"`
	LotID       *int64 `json:"lotId,omitempty"`
	DialogID    *int64 `json:"dialogId,omitempty"`
	ComplaintID *int64 `json:"complaintId,omitempty"`
	Count       int    `json:"count"` // сколько событий сгруппировано (серия ставок — одно уведомление)
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"` // время последнего события группы
	Read        bool   `json:"read"`
}

// NotificationPage — страница списка уведомлений.
type NotificationPage struct {
	Notifications []Notification `json:"notifications"`
	Unread        int            `json:"unread"`
	HasMore       bool           `json:"hasMore"`
}

// Сколько хранятся уведомления: прочитанные — 30 суток, любые — 60 суток.
const (
	NotificationReadTTLDays = 30
	NotificationMaxTTLDays  = 60
	NotificationPageSize    = 20
	NotificationPageMax     = 50
)
