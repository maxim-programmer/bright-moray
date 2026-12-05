package model

// Типы жалоб.
const (
	ComplaintNoContact  = "no_contact"      // не вышел на связь (только между продавцом и победителем)
	ComplaintSuspicious = "suspicious_bids" // подозрительные ставки (на участника торгов)
	ComplaintProhibited = "prohibited_item" // запрещённый товар (на продавца)
	ComplaintOther      = "other"
)

// Статусы жалобы.
const (
	ComplaintOpen     = "open"
	ComplaintAccepted = "accepted"
	ComplaintRejected = "rejected"
)

// Санкции по принятой жалобе (кроме списания рейтинга).
const (
	SanctionFreeze = "freeze"
	SanctionBlock  = "block"
)

// Ограничения жалоб.
const (
	ComplaintDescMin      = 10
	ComplaintDescMax      = 2000
	ComplaintMaxImages    = 5
	ComplaintChatMessages = 30 // сколько последних сообщений переписки сторон прикладывается
	ComplaintsPerDay      = 10 // не больше жалоб от одного пользователя за сутки
)

// ComplaintTypes — типы в порядке показа.
var ComplaintTypes = []struct {
	Type  string `json:"type"`
	Label string `json:"label"`
}{
	{ComplaintNoContact, "Не вышел на связь"},
	{ComplaintSuspicious, "Подозрительные ставки"},
	{ComplaintProhibited, "Запрещённый товар"},
	{ComplaintOther, "Прочее"},
}

// ComplaintTypeLabel — подпись типа; неизвестный возвращается как есть.
func ComplaintTypeLabel(t string) string {
	for _, c := range ComplaintTypes {
		if c.Type == t {
			return c.Label
		}
	}
	return t
}

// ComplaintMessage — сообщение из приложенного фрагмента переписки (копия на момент подачи).
type ComplaintMessage struct {
	ID        int64  `json:"id"`
	SenderID  *int64 `json:"senderId"` // nil — системное сообщение
	Kind      string `json:"kind"`
	Body      string `json:"body"`
	CreatedAt int64  `json:"createdAt"`
}

// Complaint — жалоба. Тот, на кого пожаловались, видит её без описания и доказательств
// (Description, Images, Messages пустые): только тип, лот, статус и решение.
type Complaint struct {
	ID            int64              `json:"id"`
	LotID         int64              `json:"lotId"`
	LotTitle      string             `json:"lotTitle"`
	Type          string             `json:"type"`
	TypeLabel     string             `json:"typeLabel"`
	Status        string             `json:"status"`
	Author        PublicRef          `json:"author"`
	Target        PublicRef          `json:"target"`
	Description   string             `json:"description,omitempty"`
	Images        []LotImage         `json:"images,omitempty"`
	Messages      []ComplaintMessage `json:"messages,omitempty"`
	MessagesCount int                `json:"messagesCount"`
	CreatedAt     int64              `json:"createdAt"`
	ResolvedAt    *int64             `json:"resolvedAt,omitempty"`
	ResolvedBy    *int64             `json:"resolvedBy,omitempty"`
	Resolution    string             `json:"resolution,omitempty"`
	RatingDelta   *int               `json:"ratingDelta,omitempty"`
	Sanction      string             `json:"sanction,omitempty"`
	SanctionUntil *int64             `json:"sanctionUntil,omitempty"`
	Mine          bool               `json:"mine"` // смотрит автор жалобы (или администратор)
}

// ComplaintFilter — фильтр очереди жалоб администратора.
type ComplaintFilter struct {
	Status string // open | accepted | rejected | ""
	Type   string
	UserID int64 // жалобы от пользователя или на него
	LotID  int64
}
