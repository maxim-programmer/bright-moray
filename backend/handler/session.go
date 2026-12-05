package handler

import (
	"auction/auth"
	"auction/db"
	"auction/logging"
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"go.uber.org/zap"
)

const (
	// Access-токен (JWT) остаётся в cookie с прежним именем и Path=/: его читает и
	// WebSocket-рукопожатие. Refresh-токен виден только маршрутам авторизации.
	sessionCookie     = "session"
	refreshCookie     = "refresh_token"
	refreshCookiePath = "/api/auth"

	// Сколько хранится история токенов после предела жизни семейства (для аудита).
	sessionHistoryRetention = 7 * 24 * time.Hour
	sessionCleanupEvery     = time.Hour
)

/* ---------- cookies ---------- */

func (h *Handler) cookie(name, value, path string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   h.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	}
}

// noStore запрещает кэшировать ответы, в которых выдаются или отзываются токены.
func noStore(w http.ResponseWriter) { w.Header().Set("Cache-Control", "no-store") }

// setAuthCookies выдаёт пару cookie: свежий access-токен и переданный refresh-токен.
// refreshTTL — оставшаяся жизнь refresh-токена, и cookie живёт ровно столько же.
// Возвращает момент истечения выданного access-токена.
func (h *Handler) setAuthCookies(w http.ResponseWriter, userID int64, refreshToken string, refreshTTL time.Duration) (time.Time, error) {
	access, claims, err := h.jwt.Issue(userID)
	if err != nil {
		return time.Time{}, err
	}
	noStore(w)
	http.SetCookie(w, h.cookie(sessionCookie, access, "/", int(h.jwt.TTL().Seconds())))
	http.SetCookie(w, h.cookie(refreshCookie, refreshToken, refreshCookiePath, int(refreshTTL.Seconds())))
	return claims.ExpiresAt, nil
}

// clearAuthCookies удаляет обе cookie. Атрибуты Path и Secure должны совпадать с теми,
// с которыми cookie выдавались, иначе браузер её не удалит.
func (h *Handler) clearAuthCookies(w http.ResponseWriter) {
	noStore(w)
	http.SetCookie(w, h.cookie(sessionCookie, "", "/", -1))
	http.SetCookie(w, h.cookie(refreshCookie, "", refreshCookiePath, -1))
}

// refreshHash достаёт хеш refresh-токена из cookie запроса.
func refreshHash(r *http.Request) ([]byte, bool) {
	c, err := r.Cookie(refreshCookie)
	if err != nil {
		return nil, false
	}
	return auth.HashRefreshToken(c.Value)
}

/* ---------- создание сессии ---------- */

// startSession открывает новую сессию пользователя и выдаёт cookie.
// Если в запросе уже была сессия этого браузера, она закрывается — чтобы повторный вход
// не оставлял за собой «осиротевших» токенов.
func (h *Handler) startSession(w http.ResponseWriter, r *http.Request, userID int64) error {
	logging.SetUser(r.Context(), userID) // вход и регистрация: пользователь известен только сейчас
	if old, ok := refreshHash(r); ok {
		if err := h.q.RevokeSessionByRefreshHash(r.Context(), old, db.RevokeRelogin); err != nil {
			logging.FromContext(r.Context(), logging.ComponentAuth).
				Warn("failed to revoke previous session", zap.Error(err))
		}
	}
	token, hash, err := auth.NewRefreshToken()
	if err != nil {
		return err
	}
	st, err := h.q.CreateSession(r.Context(), userID, hash, h.cfg.RefreshIdleTTL, h.cfg.SessionMaxTTL)
	if err != nil {
		return err
	}
	_, err = h.setAuthCookies(w, userID, token, st.TTL)
	return err
}

/* ---------- проверка access-токена ---------- */

// userID возвращает id авторизованного пользователя или 0.
// Access-токен берётся из cookie, а если там его нет или он негоден — из заголовка
// Authorization: Bearer (для не-браузерных клиентов). Refresh-токен здесь не годится:
// это не JWT и проверку подписи он не пройдёт. БД не используется.
func (h *Handler) userID(r *http.Request) int64 {
	uid := h.accessUserID(r)
	logging.SetUser(r.Context(), uid) // с этого момента записи запроса получают user_id
	return uid
}

func (h *Handler) accessUserID(r *http.Request) int64 {
	if cl, ok := h.accessClaims(r); ok {
		return cl.Subject
	}
	return 0
}

// accessClaims — проверенный access-токен запроса: из cookie, а если там его нет или он негоден — из Authorization.
func (h *Handler) accessClaims(r *http.Request) (auth.Claims, bool) {
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		if cl, err := h.jwt.Verify(c.Value); err == nil {
			return cl, true
		}
	}
	if a := r.Header.Get("Authorization"); len(a) > 7 && strings.EqualFold(a[:7], "Bearer ") {
		if cl, err := h.jwt.Verify(strings.TrimSpace(a[7:])); err == nil {
			return cl, true
		}
	}
	return auth.Claims{}, false
}

// session проверяет access-токен и сверяет пользователя с БД. Access-токен живёт до 15 минут и не знает ни
// о блокировке, ни об отзыве сессий: заблокированного отсекаем (403), а токен, выпущенный до смены или
// восстановления пароля и «выйти везде», не принимаем (401 — клиент попробует refresh, но и он уже отозван).
// Удалённый пользователь проходит с found = false — что с ним делать, решает вызывающий.
// ok = false — ответ уже записан.
func (h *Handler) session(w http.ResponseWriter, r *http.Request) (uid int64, acc db.Access, found, ok bool) {
	cl, valid := h.accessClaims(r)
	if valid {
		uid = cl.Subject
	}
	logging.SetUser(r.Context(), uid)
	if uid == 0 {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Войдите в аккаунт")
		return 0, acc, false, false
	}
	if h.q == nil {
		return uid, acc, true, true
	}
	acc, err := h.q.UserAccess(r.Context(), uid)
	switch {
	case errors.Is(err, db.ErrNotFound):
		return uid, acc, false, true
	case err != nil:
		fail(w, r, err)
		return 0, acc, false, false
	case acc.Blocked:
		h.clearAuthCookies(w)
		writeError(w, http.StatusForbidden, "account_blocked", h.blockedMessage(r.Context(), uid))
		return 0, acc, true, false
	case acc.Stale(cl.IssuedAt):
		writeError(w, http.StatusUnauthorized, "unauthorized", "Сессия завершена: пароль изменён или выполнен выход на всех устройствах. Войдите снова")
		return 0, acc, true, false
	}
	return uid, acc, true, true
}

func (h *Handler) authed(fn func(w http.ResponseWriter, r *http.Request, uid int64)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, _, _, ok := h.session(w, r)
		if !ok {
			return
		}
		fn(w, r, uid)
	}
}

/* ---------- /auth/refresh, /auth/logout, /auth/logout-all ---------- */

// Refresh обменивает действующий refresh-токен (cookie) на новую пару токенов.
// Старый refresh-токен при этом перестаёт действовать (ротация).
func (h *Handler) Refresh(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	old, ok := refreshHash(r)
	if !ok {
		h.clearAuthCookies(w)
		writeError(w, http.StatusUnauthorized, "invalid_refresh", "Сессия недействительна, войдите заново")
		return
	}
	token, hash, err := auth.NewRefreshToken()
	if err != nil {
		fail(w, r, err)
		return
	}

	st, err := h.q.RotateRefreshToken(r.Context(), old, hash, h.cfg.RefreshIdleTTL, h.cfg.RefreshReuseGap)
	switch {
	case errors.Is(err, db.ErrRefreshRace):
		// Параллельный запрос (другая вкладка) только что обновил этот же токен и уже
		// выдал свежие cookie. Ничего не трогаем: клиент повторит запрос с новыми cookie.
		writeError(w, http.StatusConflict, "refresh_conflict", "Сессия только что обновлена, повторите запрос")
		return
	case errors.Is(err, db.ErrRefreshReused):
		logging.SetUser(r.Context(), st.UserID)
		logging.FromContext(r.Context(), logging.ComponentAuth).
			Warn("refresh token reuse detected, sessions revoked")
		h.clearAuthCookies(w)
		writeError(w, http.StatusUnauthorized, "refresh_reused", "Сессия завершена из соображений безопасности, войдите заново")
		return
	case errors.Is(err, db.ErrRefreshInvalid):
		h.clearAuthCookies(w)
		writeError(w, http.StatusUnauthorized, "invalid_refresh", "Сессия недействительна, войдите заново")
		return
	case err != nil:
		fail(w, r, err)
		return
	}

	logging.SetUser(r.Context(), st.UserID)
	accessExp, err := h.setAuthCookies(w, st.UserID, token, st.TTL)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":          "ok",
		"accessExpiresAt": accessExp.UnixMilli(),
	})
}

// Logout завершает текущую сессию (всё семейство её токенов) и стирает cookie.
// Нужен только refresh-cookie: выйти можно и с просроченным access-токеном.
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	if old, ok := refreshHash(r); ok {
		if err := h.q.RevokeSessionByRefreshHash(r.Context(), old, db.RevokeLogout); err != nil {
			fail(w, r, err) // cookie не стираем: токен ещё жив, пусть клиент повторит выход
			return
		}
	}
	h.clearAuthCookies(w)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// LogoutAll завершает все сессии пользователя на всех устройствах.
// Пользователь определяется по access-токену, а при его истечении — по действующему
// refresh-токену: оба доказывают владение аккаунтом.
func (h *Handler) LogoutAll(w http.ResponseWriter, r *http.Request) {
	uid := h.userID(r)
	if uid == 0 {
		if old, ok := refreshHash(r); ok {
			var err error
			if uid, err = h.q.UserIDByActiveRefreshHash(r.Context(), old); err != nil && !errors.Is(err, db.ErrNotFound) {
				fail(w, r, err)
				return
			}
			logging.SetUser(r.Context(), uid)
		}
	}
	if uid == 0 {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Войдите в аккаунт")
		return
	}
	if _, err := h.q.RevokeUserSessions(r.Context(), uid, db.RevokeLogoutAll); err != nil {
		fail(w, r, err)
		return
	}
	h.hub.EndSessions(uid)
	h.clearAuthCookies(w)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

/* ---------- очистка истории ---------- */

// StartSessionCleanup раз в час удаляет историю токенов давно истёкших сессий.
// Работает до отмены ctx. Вызывать один раз при старте.
func (h *Handler) StartSessionCleanup(ctx context.Context) {
	lg := h.logger().With(zap.String("component", logging.ComponentAuth))
	go func() {
		t := time.NewTicker(sessionCleanupEvery)
		defer t.Stop()
		for {
			cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			n, err := h.q.DeleteExpiredSessions(cctx, sessionHistoryRetention)
			cancel()
			switch {
			case err != nil && ctx.Err() == nil:
				lg.Error("expired sessions cleanup failed", zap.Error(err))
			case n > 0:
				lg.Info("expired session tokens deleted", zap.Int64("count", n))
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}
