package model

import (
	"unicode"
	"unicode/utf8"
)

// Категории жалоб. От категории зависит, какие причины и доказательства доступны.
const (
	CategoryChat    = "chat"    // общение в чате: прикрепляются последние сообщения диалога
	CategoryAuction = "auction" // аукцион: только участники завершённых торгов, жалоба привязана к лоту
	CategoryProfile = "profile" // профиль: никнейм, выдаёт себя за другого
	CategoryOther   = "other"
)

// Причины жалоб.
const (
	ComplaintNoContact     = "no_contact"      // не вышел на связь (только между продавцом и победителем)
	ComplaintSuspicious    = "suspicious_bids" // подозрительные ставки (на участника торгов)
	ComplaintProhibited    = "prohibited_item" // запрещённый товар (на продавца)
	ComplaintInsult        = "insult"
	ComplaintSpam          = "spam"
	ComplaintFraud         = "fraud"
	ComplaintBadUsername   = "bad_username"
	ComplaintImpersonation = "impersonation"
	ComplaintOther         = "other"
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

// ComplaintReason — причина жалобы внутри категории.
type ComplaintReason struct {
	Type  string `json:"type"`
	Label string `json:"label"`
}

// ComplaintCategory — категория с допустимыми причинами.
type ComplaintCategory struct {
	ID    string            `json:"id"`
	Label string            `json:"label"`
	Types []ComplaintReason `json:"types"`
}

// ComplaintCategories — категории и причины в порядке показа.
var ComplaintCategories = []ComplaintCategory{
	{CategoryChat, "Общение в чате", []ComplaintReason{
		{ComplaintInsult, "Оскорбления или угрозы"},
		{ComplaintSpam, "Спам или реклама"},
		{ComplaintFraud, "Мошенничество"},
		{ComplaintOther, "Другое"},
	}},
	{CategoryAuction, "Аукцион", []ComplaintReason{
		{ComplaintNoContact, "Не вышел на связь"},
		{ComplaintSuspicious, "Подозрительные ставки"},
		{ComplaintProhibited, "Запрещённый товар"},
		{ComplaintOther, "Другое"},
	}},
	{CategoryProfile, "Профиль", []ComplaintReason{
		{ComplaintBadUsername, "Неприемлемый никнейм"},
		{ComplaintImpersonation, "Выдаёт себя за другого"},
		{ComplaintOther, "Другое"},
	}},
	{CategoryOther, "Прочее", []ComplaintReason{{ComplaintOther, "Другое"}}},
}

// ComplaintCategoryByID — категория по id; false — такой нет.
func ComplaintCategoryByID(id string) (ComplaintCategory, bool) {
	for _, c := range ComplaintCategories {
		if c.ID == id {
			return c, true
		}
	}
	return ComplaintCategory{}, false
}

// Allows: причина t допустима в этой категории.
func (c ComplaintCategory) Allows(t string) bool {
	for _, r := range c.Types {
		if r.Type == t {
			return true
		}
	}
	return false
}

// ComplaintTitle — категория и причина одной строкой: «Аукцион: не вышел на связь», «Прочее».
func ComplaintTitle(category, typ string) string {
	c, ok := ComplaintCategoryByID(category)
	if !ok {
		return category
	}
	return c.title(typ)
}

func (c ComplaintCategory) title(typ string) string {
	if typ == ComplaintOther {
		return c.Label
	}
	for _, r := range c.Types {
		if r.Type == typ {
			first, n := utf8.DecodeRuneInString(r.Label)
			return c.Label + ": " + string(unicode.ToLower(first)) + r.Label[n:]
		}
	}
	return c.Label
}

// ComplaintTypeLabel — подпись причины в категории.
func ComplaintTypeLabel(category, typ string) string {
	if c, ok := ComplaintCategoryByID(category); ok {
		for _, r := range c.Types {
			if r.Type == typ {
				return r.Label
			}
		}
	}
	return typ
}

// ComplaintMessage — сообщение из приложенного фрагмента переписки (копия на момент подачи).
type ComplaintMessage struct {
	ID        int64  `json:"id"`
	SenderID  *int64 `json:"senderId"` // nil — системное сообщение
	Kind      string `json:"kind"`
	Body      string `json:"body"`
	LotID     *int64 `json:"lotId,omitempty"` // лот, к которому относится системное сообщение
	CreatedAt int64  `json:"createdAt"`
}

// ComplaintChat — переписка по жалобе, прочитанная администратором (от старых сообщений к новым).
type ComplaintChat struct {
	Messages []ComplaintMessage `json:"messages"`
	HasMore  bool               `json:"hasMore"` // есть более ранние сообщения (только для чтения всего диалога)
}

// ComplaintLot — завершённый лот, по которому один пользователь может пожаловаться на другого.
type ComplaintLot struct {
	ID    int64    `json:"id"`
	Title string   `json:"title"`
	Types []string `json:"types"` // допустимые причины
}

// ComplaintOptions — что доступно в форме жалобы на конкретного пользователя.
type ComplaintOptions struct {
	HasChat     bool           `json:"hasChat"`     // с пользователем есть переписка
	Lots        []ComplaintLot `json:"lots"`        // общие завершённые торги без моей жалобы
	Open        []string       `json:"open"`        // категории, где моя жалоба ещё не рассмотрена
	ChatBlocked bool           `json:"chatBlocked"` // я запретил пользователю писать мне
}

// Complaint — жалоба. Тот, на кого пожаловались, видит её без описания и доказательств
// (Description, Images, Messages пустые): только категория, причина, лот, статус и решение. Кто пожаловался,
// он узнаёт лишь по жалобе на аукцион; в остальных категориях Author пустой (id = 0).
type Complaint struct {
	ID            int64              `json:"id"`
	Category      string             `json:"category"`
	Title         string             `json:"title"`           // категория и причина одной строкой
	LotID         *int64             `json:"lotId,omitempty"` // только у жалоб на аукцион
	LotTitle      string             `json:"lotTitle,omitempty"`
	DialogID      *int64             `json:"dialogId,omitempty"` // только у жалоб на общение, видит администратор
	Type          string             `json:"type"`
	TypeLabel     string             `json:"typeLabel"`
	Status        string             `json:"status"`
	Author        PublicRef          `json:"author"`
	Target        PublicRef          `json:"target"`
	TargetWas     string             `json:"targetWas,omitempty"` // никнейм на момент жалобы, если его сменили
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
	Status   string // open | accepted | rejected | ""
	Category string
	Type     string
	UserID   int64 // жалобы от пользователя или на него
	LotID    int64
}
