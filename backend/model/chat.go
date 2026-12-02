package model

import (
	"strings"
	"unicode/utf8"
)

// Внутренний чат.

// Виды сообщений (колонка chat_messages.kind).
const (
	ChatKindText   = "text"   // обычное сообщение пользователя
	ChatKindSystem = "system" // системное (sender_id = NULL), например итог аукциона
)

// Лимиты чата.
const (
	ChatMaxBodyRunes = 1000 // длина сообщения пользователя, символов
	ChatHistoryLimit = 50   // сообщений на страницу истории по умолчанию
	ChatHistoryMax   = 100  // не больше за один запрос
	ChatDialogsMax   = 100  // диалогов в списке
	ChatSearchLimit  = 20   // пользователей в поиске

	ChatReportReason   = 500 // длина текста жалобы, символов
	ChatReportMessages = 30  // сколько последних сообщений прикрепляется к жалобе
)

// Статусы жалобы (колонка chat_reports.status).
const (
	ReportOpen      = "open"      // ждёт рассмотрения
	ReportResolved  = "resolved"  // рассмотрена, нарушение подтверждено
	ReportDismissed = "dismissed" // рассмотрена, отклонена
)

// ChatPeer — собеседник.
type ChatPeer struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
}

// ChatMessage — сообщение диалога. SenderID = null у системных сообщений.
type ChatMessage struct {
	ID        int64  `json:"id"`
	DialogID  int64  `json:"dialogId"`
	SenderID  *int64 `json:"senderId"`
	Kind      string `json:"kind"`
	Body      string `json:"body"`
	LotID     *int64 `json:"lotId,omitempty"` // лот, к которому относится системное сообщение
	CreatedAt int64  `json:"createdAt"`
}

// ChatDialog — диалог глазами одного из участников.
// «Прочитано»: моё сообщение прочитано собеседником, если его id <= peerReadId.
type ChatDialog struct {
	ID          int64        `json:"id"`
	Peer        ChatPeer     `json:"peer"`
	LastMessage *ChatMessage `json:"lastMessage"` // null — сообщений ещё нет
	Unread      int          `json:"unread"`      // непрочитанных мной сообщений в диалоге
	MyReadID    int64        `json:"myReadId"`
	PeerReadID  int64        `json:"peerReadId"`
	BlockedByMe bool         `json:"blockedByMe"` // я заблокировал собеседника
	BlockedMe   bool         `json:"blockedMe"`   // собеседник заблокировал меня
	CreatedAt   int64        `json:"createdAt"`
	UpdatedAt   int64        `json:"updatedAt"` // время последнего сообщения
}

// ChatUser — результат поиска пользователей для нового диалога (в пределах общежития).
type ChatUser struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	DialogID *int64 `json:"dialogId,omitempty"` // диалог уже есть
}

// ChatHistory — страница истории диалога: сообщения от старых к новым.
type ChatHistory struct {
	Messages   []ChatMessage `json:"messages"`
	HasMore    bool          `json:"hasMore"` // есть более старые сообщения
	MyReadID   int64         `json:"myReadId"`
	PeerReadID int64         `json:"peerReadId"`
}

// NormalizeChatBody приводит текст сообщения к виду для хранения и проверяет его:
// убирает управляющие символы (кроме перевода строки и табуляции), обрезает пробелы по краям.
// Второе значение — ошибка валидации (nil, если всё в порядке).
func NormalizeChatBody(s string) (string, *APIError) {
	if !utf8.ValidString(s) {
		return "", Errf(400, "validation", "Некорректный текст сообщения")
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if s == "" {
		return "", Errf(400, "validation", "Сообщение не может быть пустым")
	}
	if utf8.RuneCountInString(s) > ChatMaxBodyRunes {
		return "", Errf(400, "validation", "Сообщение не длиннее %d символов", ChatMaxBodyRunes)
	}
	return s, nil
}

// NormalizeChatReason проверяет текст жалобы: убирает управляющие символы и пробелы по краям.
func NormalizeChatReason(s string) (string, *APIError) {
	if !utf8.ValidString(s) {
		return "", Errf(400, "validation", "Некорректный текст жалобы")
	}
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.ReplaceAll(s, "\r\n", "\n")))
	if s == "" {
		return "", Errf(400, "validation", "Опишите, что не так")
	}
	if utf8.RuneCountInString(s) > ChatReportReason {
		return "", Errf(400, "validation", "Текст жалобы не длиннее %d символов", ChatReportReason)
	}
	return s, nil
}

// ChatReport — жалоба на диалог (сведения без текста переписки).
type ChatReport struct {
	ID         int64    `json:"id"`
	DialogID   int64    `json:"dialogId"`
	Status     string   `json:"status"`
	Reason     string   `json:"reason"`
	Reporter   ChatPeer `json:"reporter"` // кто пожаловался
	Reported   ChatPeer `json:"reported"` // на кого
	Attached   int      `json:"attached"` // сколько сообщений прикреплено как доказательства
	CreatedAt  int64    `json:"createdAt"`
	ResolvedAt *int64   `json:"resolvedAt"`
	ResolvedBy *int64   `json:"resolvedBy,omitempty"`
	Resolution string   `json:"resolution,omitempty"`
}

// ChatReportFilter — фильтр списка жалоб.
type ChatReportFilter struct {
	Status     string // open | resolved | dismissed | ""
	ReportedID int64  // жалобы на этого пользователя
}

// ChatReportView — жалоба вместе с прочитанными администратором сообщениями (от старых к новым).
type ChatReportView struct {
	Report   ChatReport    `json:"report"`
	Messages []ChatMessage `json:"messages"`
	HasMore  bool          `json:"hasMore"` // есть более старые сообщения (только для чтения всего диалога)
}
