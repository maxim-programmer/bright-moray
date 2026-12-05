package model

// Коды восстановления доступа.
const (
	RecoveryCodesCount  = 10 // столько кодов выдаётся за раз
	RecoveryCodeLetters = 12 // символов в коде (без дефисов): 60 бит случайности
	RecoveryCodesLow    = 3  // столько и меньше неиспользованных — пора выпустить новые
)

// RecoveryStatus — сколько кодов осталось (сами коды после выдачи не показываются).
type RecoveryStatus struct {
	Total     int    `json:"total"`
	Remaining int    `json:"remaining"`
	IssuedAt  *int64 `json:"issuedAt,omitempty"` // когда выпущен текущий набор; nil — кодов нет
}
