package model

import "fmt"

// Все JSON-поля — camelCase, время — миллисекунды Unix (как в моках фронтенда).

type Dorm struct {
	ID   int16  `json:"id"`
	Name string `json:"name"`
}

// Роли пользователей.
const (
	RoleUser  = "user"
	RoleAdmin = "admin"
)

// User — полный профиль, отдаётся только самому пользователю.
type User struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	Password  string `json:"-"`
	Name      string `json:"name"`
	DormID    int16  `json:"dormId"` // 0 — общежитие не выбрано (у администратора, созданного через терминал)
	CreatedAt int64  `json:"createdAt"`
	Role      string `json:"role"`   // user | admin
	Blocked   bool   `json:"-"`      // заблокированный пользователь не может войти и пользоваться сервисом
	Frozen    bool   `json:"frozen"` // замороженный пользователь входит и смотрит, но не делает ставок, не создаёт лотов и не пишет в чат
	// FrozenUntil — когда заморозка снимется сама (мс Unix; nil — бессрочно или не заморожен)
	FrozenUntil  *int64 `json:"frozenUntil,omitempty"`
	FrozenReason string `json:"frozenReason,omitempty"`
	Rating       int    `json:"rating"`
}

// IsAdmin сообщает, что у пользователя роль администратора.
func (u User) IsAdmin() bool { return u.Role == RoleAdmin }

// Статусы лота (колонка lots.status).
const (
	StatusPending   = "pending"   // ожидает одобрения администратора
	StatusApproved  = "approved"  // одобрен, ожидает начала аукциона
	StatusRejected  = "rejected"  // отклонён администратором
	StatusActive    = "active"    // участвует в аукционе
	StatusFinished  = "finished"  // аукцион завершён
	StatusCancelled = "cancelled" // аукцион отменён
)

type Category struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Subs        []Subcategory `json:"subs"`
}

type Subcategory struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Contact struct {
	Role     string     `json:"role"` // «Победитель» или «Продавец»
	Name     string     `json:"name"`
	UserID   int64      `json:"userId"`             // с ним можно открыть диалог: POST /api/chat/dialogs { userId }
	DialogID *int64     `json:"dialogId,omitempty"` // диалог уже есть (создаётся автоматически после аукциона)
	Deal     *DealState `json:"deal,omitempty"`     // сделка по лоту глазами смотрящего
}

// MaxLotImages — сколько фото можно прикрепить к одному лоту.
const MaxLotImages = 5

// LotImage — фото лота: полноразмерная картинка и миниатюра для каталога (url вида /uploads/<имя>).
// ID — идентификатор записи; у только что загруженного, ещё не сохранённого фото он 0.
type LotImage struct {
	ID    int64  `json:"id"`
	URL   string `json:"url"`
	Thumb string `json:"thumb"`
}

type Lot struct {
	ID             int64    `json:"id"`
	Title          string   `json:"title"`
	Description    string   `json:"description"`
	Image          string   `json:"image"` // главное фото (полный размер)
	Thumb          string   `json:"thumb"` // его миниатюра для каталога
	Category       string   `json:"category"`
	Subcategory    string   `json:"subcategory"`
	AuthorID       int64    `json:"authorId"`
	AuthorUsername string   `json:"authorUsername"`
	DormID         int16    `json:"dormId"` // общежитие автора
	StartPrice     int      `json:"startPrice"`
	Step           int      `json:"step"`
	CurrentPrice   int      `json:"currentPrice"`
	MinBid         int      `json:"minBid"`
	BidsCount      int      `json:"bidsCount"`
	LeaderID       *int64   `json:"leaderId"`
	MyMaxBid       int      `json:"myMaxBid"` // 0 — если ставок нет или не авторизован
	// MyComplaintID — моя жалоба по этому лоту (одна на лот): после окончания торгов
	MyComplaintID *int64   `json:"myComplaintId,omitempty"`
	CreatedAt     int64    `json:"createdAt"`
	EndsAt        int64    `json:"endsAt"`
	Status        string   `json:"status"` // pending | approved | rejected | active | finished | cancelled (active — уже с учётом ends_at)
	Contact       *Contact `json:"contact,omitempty"`
	// Все фото по порядку (первое — главное). Есть только в ответах по одному лоту, в списках — нет.
	Images []LotImage `json:"images,omitempty"`

	// Модерация. Причину (отказа, снятия, отмены) видят автор лота и администраторы.
	DurationSec int64 `json:"durationSec"` // заявленная длительность аукциона
	// Антиснайп лота: ставка в последние AntiSnipeWindowSec секунд продлевает аукцион на AntiSnipeExtendSec.
	// Оба значения 0 — продление выключено.
	AntiSnipeWindowSec int    `json:"antiSnipeWindowSec"`
	AntiSnipeExtendSec int    `json:"antiSnipeExtendSec"`
	StartsAt           *int64 `json:"startsAt"`         // начало аукциона (мс Unix); nil — ещё не назначено
	Hidden             bool   `json:"hidden,omitempty"` // снят с публикации администратором
	ModerationReason   string `json:"moderationReason,omitempty"`
	ModeratedBy        *int64 `json:"moderatedBy,omitempty"` // только в ответах для администратора
	ModeratedAt        *int64 `json:"moderatedAt,omitempty"` // только в ответах для администратора
}

type Bid struct {
	ID        int64  `json:"id"`
	LotID     int64  `json:"lotId"`
	UserID    int64  `json:"userId"`
	Username  string `json:"username"`
	Amount    int    `json:"amount"`
	CreatedAt int64  `json:"createdAt"`
}

type Stats struct {
	Created      int `json:"created"`
	Participated int `json:"participated"`
	Won          int `json:"won"`
	Sold         int `json:"sold"`
	Rating       int `json:"rating"`     // текущий рейтинг (см. RatingChange)
	Deals        int `json:"deals"`      // состоявшиеся сделки (подтверждены обеими сторонами)
	Complaints   int `json:"complaints"` // подтверждённые жалобы на пользователя
}

// PublicProfile — профиль, доступный другим пользователям. В нём нет внутренних
// идентификаторов и сведений о блокировке аккаунта.
type PublicProfile struct {
	Username   string             `json:"username"`
	Name       string             `json:"name"`
	Dorm       string             `json:"dorm"`
	Stats      PublicProfileStats `json:"stats"`
	ActiveLots []Lot              `json:"activeLots"`
}

// PublicProfileStats — публичная статистика пользователя за всё время.
type PublicProfileStats struct {
	Participated int `json:"participated"`
	Lots         int `json:"lots"`
	Won          int `json:"won"`
	Rating       int `json:"rating"`
	Deals        int `json:"deals"`      // состоявшиеся сделки
	Complaints   int `json:"complaints"` // только подтверждённые жалобы
}

type LotFilter struct {
	Category, Sub, Q, Status, Sort string
	PriceMin, PriceMax             int
	DormID                         int
	AuthorID, BidderID             int64
	// All отключает ограничение публичной видимости (лоты на модерации, отклонённые,
	// снятые с публикации). Включается только для «моих» списков и административных запросов.
	All bool
	// Started оставляет только лоты, прошедшие модерацию и дошедшие до аукциона
	// (active, finished, cancelled) — «аукционы» в админ-панели.
	Started bool
}

// APIError — ожидаемая ошибка бизнес-правил: хэндлер отдаёт её как есть.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string { return e.Message }

func Errf(status int, code, format string, a ...any) *APIError {
	return &APIError{Status: status, Code: code, Message: fmt.Sprintf(format, a...)}
}

// BlockedMessage — текст ошибки account_blocked. Причина блокировки, если администратор её указал,
// идёт второй строкой.
func BlockedMessage(reason string) string {
	const base = "Ваш аккаунт заблокирован администратором"
	if reason == "" {
		return base
	}
	return base + ".\nПричина: " + reason
}

// FrozenMessage — текст ошибки account_frozen: замороженный аккаунт не делает ставок, не создаёт
// лотов и не пишет в чат.
func FrozenMessage(reason string) string {
	const base = "Ваш аккаунт заморожен: ставки, создание лотов и сообщения в чате недоступны"
	if reason == "" {
		return base
	}
	return base + ".\nПричина: " + reason
}
