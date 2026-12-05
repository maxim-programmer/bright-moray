package handler

import (
	"auction/db"
	"auction/logging"
	"auction/model"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"go.uber.org/zap"
	"golang.org/x/crypto/bcrypt"
)

// Восстановление доступа по одноразовым кодам. Почты и телефона у аккаунтов нет, поэтому при регистрации
// пользователь получает 10 кодов (показываются один раз) и может по любому из них задать новый пароль.
// Сброс отзывает все сессии и уже выданные access-токены, закрывает WebSocket-соединения.
// Попытки ограничены по IP и по никнейму (перебор кодов одного аккаунта с разных адресов тоже упирается в лимит).

// Алфавит кодов: латиница без I и O (их путают с 1 и 0) и цифры 2–9 — ровно 32 символа, 5 бит на символ.
const recoveryAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// normalizeRecoveryCode приводит введённый код к виду, который хешируется: верхний регистр, без пробелов и дефисов.
func normalizeRecoveryCode(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if r == '-' || r == ' ' || r == '\t' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// recoveryHash — SHA-256 нормализованного кода. Соль не нужна: в коде 60 случайных бит, словаря под него нет.
func recoveryHash(code string) []byte {
	sum := sha256.Sum256([]byte("auction-recovery-v1:" + normalizeRecoveryCode(code)))
	return sum[:]
}

// newRecoveryCodes выпускает набор кодов вида XXXX-XXXX-XXXX и их хеши для БД.
func newRecoveryCodes() (codes []string, hashes [][]byte, err error) {
	seen := map[string]bool{}
	for len(codes) < model.RecoveryCodesCount {
		raw := make([]byte, model.RecoveryCodeLetters)
		if _, err := rand.Read(raw); err != nil {
			return nil, nil, err
		}
		var b strings.Builder
		for i, x := range raw {
			if i > 0 && i%4 == 0 {
				b.WriteByte('-')
			}
			b.WriteByte(recoveryAlphabet[x&31])
		}
		code := b.String()
		if seen[code] {
			continue
		}
		seen[code] = true
		codes = append(codes, code)
		hashes = append(hashes, recoveryHash(code))
	}
	return codes, hashes, nil
}

type recoverReq struct {
	Username    string `json:"username"`
	Code        string `json:"code"`
	NewPassword string `json:"newPassword"`
	Confirm     string `json:"confirm"`
}

type recoverResp struct {
	model.User
	RemainingCodes int  `json:"remainingCodes"`
	SignedIn       bool `json:"signedIn"` // этому устройству открыта новая сессия
}

// Recover — POST /api/auth/recover: новый пароль по коду восстановления.
func (h *Handler) Recover(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	var req recoverReq
	if !decode(w, r, &req) {
		return
	}
	ip := clientIP(r)
	username := strings.TrimSpace(req.Username)
	// оба лимита считают каждую попытку; никнейм — без учёта регистра, как при входе
	if !h.recoverRate.allow(ip) || !h.recoverUserRate.allow(strings.ToLower(username)) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "Слишком много попыток восстановления, попробуйте позже")
		return
	}
	if username == "" || strings.TrimSpace(req.Code) == "" || req.NewPassword == "" {
		writeError(w, http.StatusBadRequest, "validation", "Заполните все поля")
		return
	}
	if msg := validPassword(req.NewPassword); msg != "" {
		writeError(w, http.StatusBadRequest, "validation", msg)
		return
	}
	if req.Confirm != "" && req.Confirm != req.NewPassword {
		writeError(w, http.StatusBadRequest, "validation", "Пароли не совпадают")
		return
	}
	// хеш нового пароля считаем до поиска пользователя: время ответа не выдаёт, есть ли такой никнейм
	hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		fail(w, r, err)
		return
	}
	code := normalizeRecoveryCode(req.Code)
	if len(code) != model.RecoveryCodeLetters {
		writeError(w, http.StatusBadRequest, "invalid_recovery", "Неверный никнейм или код восстановления")
		return
	}
	res, err := h.q.ResetPasswordByCode(r.Context(), username, recoveryHash(code), string(hash), db.TokensCutoff(), ip)
	switch {
	case errors.Is(err, db.ErrNotFound), errors.Is(err, db.ErrBadRecoveryCode):
		writeError(w, http.StatusBadRequest, "invalid_recovery", "Неверный никнейм или код восстановления")
		return
	case errors.Is(err, db.ErrUserBlocked):
		writeError(w, http.StatusForbidden, "account_blocked", h.blockedMessage(r.Context(), res.User.ID))
		return
	case err != nil:
		fail(w, r, err)
		return
	}
	h.hub.EndSessions(res.User.ID)
	h.recoverRate.reset(ip)
	signedIn := true
	if err := h.startSession(w, r, res.User.ID); err != nil {
		// пароль уже сменён: пусть войдёт с ним обычным способом
		logging.FromContext(r.Context(), logging.ComponentAuth).
			Warn("failed to start session after password reset", zap.Error(err))
		h.clearAuthCookies(w)
		signedIn = false
	}
	writeJSON(w, http.StatusOK, recoverResp{User: res.User, RemainingCodes: res.Remaining, SignedIn: signedIn})
}

// RecoveryStatus — GET /api/me/recovery-codes: сколько кодов осталось.
func (h *Handler) RecoveryStatus(w http.ResponseWriter, r *http.Request, uid int64) {
	st, err := h.q.RecoveryStatus(r.Context(), uid)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

type regenerateCodesReq struct {
	Password string `json:"password"`
}

// RegenerateRecoveryCodes — POST /api/me/recovery-codes: новый набор кодов (старые перестают действовать).
// Нужен текущий пароль: иначе забытая открытой вкладка позволила бы забрать аккаунт.
func (h *Handler) RegenerateRecoveryCodes(w http.ResponseWriter, r *http.Request, uid int64) {
	noStore(w)
	var req regenerateCodesReq
	if !decode(w, r, &req) {
		return
	}
	if !h.recoveryCodesRate.allow(strconv.FormatInt(uid, 10)) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "Слишком много попыток, попробуйте позже")
		return
	}
	if req.Password == "" {
		writeError(w, http.StatusBadRequest, "validation", "Введите текущий пароль")
		return
	}
	user, err := h.q.GetUserByID(r.Context(), uid)
	if err != nil {
		fail(w, r, err)
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.Password)) != nil {
		writeError(w, http.StatusBadRequest, "wrong_password", "Текущий пароль указан неверно")
		return
	}
	codes, hashes, err := newRecoveryCodes()
	if err != nil {
		fail(w, r, err)
		return
	}
	st, err := h.q.ReplaceRecoveryCodes(r.Context(), uid, hashes)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"codes": codes, "status": st})
}
