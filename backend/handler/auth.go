package handler

import (
	"auction/db"
	"auction/logging"
	"auction/model"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"go.uber.org/zap"
	"golang.org/x/crypto/bcrypt"
)

var usernameRe = regexp.MustCompile(`^[\p{L}\p{N}_.-]{3,32}$`)

func mustHash(p string) []byte {
	b, err := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
	if err != nil {
		panic(err)
	}
	return b
}

func validUsername(s string) string {
	if !usernameRe.MatchString(s) {
		return "Никнейм: 3–32 символа, буквы, цифры, «_», «.» или «-»"
	}
	return ""
}

// bcrypt учитывает только первые 72 байта — длиннее не принимаем.
func validPassword(s string) string {
	if len(s) < 6 {
		return "Пароль должен быть не короче 6 символов"
	}
	if len(s) > 72 {
		return "Пароль не должен быть длиннее 72 байт"
	}
	return ""
}

type registerReq struct {
	Username string `json:"username"`
	DormID   int16  `json:"dormId"`
	Password string `json:"password"`
	Confirm  string `json:"confirm"`
}

func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var req registerReq
	if !decode(w, r, &req) {
		return
	}
	req.Username = strings.TrimSpace(req.Username)

	if req.Username == "" || req.Password == "" || req.DormID == 0 {
		writeError(w, http.StatusBadRequest, "validation", "Заполните все поля")
		return
	}
	for _, msg := range []string{validUsername(req.Username), validPassword(req.Password)} {
		if msg != "" {
			writeError(w, http.StatusBadRequest, "validation", msg)
			return
		}
	}
	if req.Confirm != "" && req.Confirm != req.Password {
		writeError(w, http.StatusBadRequest, "validation", "Пароли не совпадают")
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		fail(w, r, err)
		return
	}
	// коды восстановления создаются вместе с аккаунтом и показываются один раз — в ответе на регистрацию
	codes, codeHashes, err := newRecoveryCodes()
	if err != nil {
		fail(w, r, err)
		return
	}
	user, err := h.q.RegisterUser(r.Context(), req.Username, string(hash), req.DormID, codeHashes)
	switch {
	case errors.Is(err, db.ErrConflict):
		writeError(w, http.StatusConflict, "username_taken", "Такой никнейм уже занят")
		return
	case errors.Is(err, db.ErrBadRef):
		writeError(w, http.StatusBadRequest, "validation", "Выберите общежитие из списка")
		return
	case err != nil:
		fail(w, r, err)
		return
	}
	h.logEvent(r, db.EventInput{
		Type: model.EvUserRegistered, UserID: user.ID, ActorID: user.ID,
		Details: map[string]any{"username": user.Username},
	})
	if err := h.startSession(w, r, user.ID); err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, registerResp{User: user, RecoveryCodes: codes})
}

// registerResp — пользователь и его коды восстановления (больше нигде не показываются).
type registerResp struct {
	model.User
	RecoveryCodes []string `json:"recoveryCodes"`
}

type loginReq struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginReq
	if !decode(w, r, &req) {
		return
	}
	ip := clientIP(r)
	if !h.loginRate.allow(ip) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "Слишком много попыток входа, попробуйте позже")
		return
	}

	user, err := h.q.GetUserByUsername(r.Context(), strings.TrimSpace(req.Username))
	hash := h.dummyHash
	if err == nil {
		hash = []byte(user.Password)
	}
	okPass := bcrypt.CompareHashAndPassword(hash, []byte(req.Password)) == nil
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		fail(w, r, err)
		return
	}
	if err != nil || !okPass {
		writeError(w, http.StatusUnauthorized, "bad_credentials", "Неверный никнейм или пароль")
		return
	}

	if user.Blocked { // пароль верный, но войти заблокированному нельзя
		writeError(w, http.StatusForbidden, "account_blocked", h.blockedMessage(r.Context(), user.ID))
		return
	}

	h.loginRate.reset(ip)
	if err := h.startSession(w, r, user.ID); err != nil {
		fail(w, r, err)
		return
	}
	h.logEvent(r, db.EventInput{
		Type: model.EvUserLogin, UserID: user.ID, ActorID: user.ID,
		Details: map[string]any{"ip": ip},
	})
	writeJSON(w, http.StatusOK, user)
}

func (h *Handler) Me(w http.ResponseWriter, r *http.Request, uid int64) {
	user, err := h.q.GetUserByID(r.Context(), uid)
	if errors.Is(err, db.ErrNotFound) { // пользователь удалён, а токен ещё жив
		h.clearAuthCookies(w)
		writeError(w, http.StatusUnauthorized, "unauthorized", "Войдите в аккаунт")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, user)
}

type profileReq struct {
	DormID int16 `json:"dormId"`
}

func (h *Handler) UpdateProfile(w http.ResponseWriter, r *http.Request, uid int64) {
	var req profileReq
	if !decode(w, r, &req) {
		return
	}
	if req.DormID == 0 {
		writeError(w, http.StatusBadRequest, "validation", "Выберите общежитие из списка")
		return
	}
	user, err := h.q.UpdateProfile(r.Context(), uid, req.DormID)
	switch {
	case errors.Is(err, db.ErrBadRef):
		writeError(w, http.StatusBadRequest, "validation", "Выберите общежитие из списка")
	case err != nil:
		fail(w, r, err)
	default:
		writeJSON(w, http.StatusOK, user)
	}
}

type usernameReq struct {
	NewUsername string `json:"newUsername"`
}

func (h *Handler) ChangeUsername(w http.ResponseWriter, r *http.Request, uid int64) {
	var req usernameReq
	if !decode(w, r, &req) {
		return
	}
	req.NewUsername = strings.TrimSpace(req.NewUsername)
	if req.NewUsername == "" {
		writeError(w, http.StatusBadRequest, "validation", "Введите новый никнейм")
		return
	}
	if msg := validUsername(req.NewUsername); msg != "" {
		writeError(w, http.StatusBadRequest, "validation", msg)
		return
	}
	user, err := h.q.ChangeUsername(r.Context(), uid, req.NewUsername)
	if errors.Is(err, db.ErrConflict) {
		writeError(w, http.StatusConflict, "username_taken", "Такой никнейм уже занят")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, user)
}

type passwordReq struct {
	Current     string `json:"current"`
	NewPassword string `json:"newPassword"`
	Confirm     string `json:"confirm"`
}

func (h *Handler) ChangePassword(w http.ResponseWriter, r *http.Request, uid int64) {
	var req passwordReq
	if !decode(w, r, &req) {
		return
	}
	if req.Current == "" || req.NewPassword == "" || req.Confirm == "" {
		writeError(w, http.StatusBadRequest, "validation", "Заполните все поля")
		return
	}
	user, err := h.q.GetUserByID(r.Context(), uid)
	if err != nil {
		fail(w, r, err)
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.Current)) != nil {
		writeError(w, http.StatusBadRequest, "wrong_password", "Текущий пароль указан неверно")
		return
	}
	if msg := validPassword(req.NewPassword); msg != "" {
		writeError(w, http.StatusBadRequest, "validation", msg)
		return
	}
	if req.NewPassword != req.Confirm {
		writeError(w, http.StatusBadRequest, "validation", "Пароли не совпадают")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		fail(w, r, err)
		return
	}
	// Все сессии пользователя (на всех устройствах) отзываются в той же транзакции,
	// выданные раньше access-токены перестают приниматься, открытые WebSocket закрываются.
	if err := h.q.ChangePassword(r.Context(), uid, string(hash)); err != nil {
		fail(w, r, err)
		return
	}
	h.hub.EndSessions(uid)
	// Это устройство остаётся в аккаунте: ему сразу открывается новая сессия.
	// Если не получилось — просто стираем cookie, и пользователь войдёт с новым паролем.
	if err := h.startSession(w, r, uid); err != nil {
		logging.FromContext(r.Context(), logging.ComponentAuth).
			Warn("failed to start session after password change", zap.Error(err))
		h.clearAuthCookies(w)
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
