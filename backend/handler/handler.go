package handler

import (
	"auction/auth"
	"auction/config"
	"auction/db"
	"auction/live"
	"auction/logging"
	"auction/model"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"go.uber.org/zap"
)

const maxJSONBody = 1 << 20

type Handler struct {
	q         *db.Queries
	cfg       config.Config
	jwt       *auth.JWT // access-токены
	loginRate *limiter
	// загрузка картинок нагружает процессор (перекодирование): ограничиваем по пользователю
	uploadRate *limiter
	hub        *live.Hub // WebSocket-рассылка, таймеры завершения
	log        *zap.Logger
	// хеш-пустышка: сравниваем с ним, когда пользователь не найден,
	// чтобы время ответа не выдавало существование никнейма
	dummyHash []byte

	// чат: поиск людей и создание диалогов (отправку сообщений ограничивает хаб)
	chatSearchRate *limiter
	chatOpenRate   *limiter
	chatReportRate *limiter

	// восстановление доступа: попытки по IP и по никнейму, перевыпуск кодов — по пользователю
	recoverRate       *limiter
	recoverUserRate   *limiter
	recoveryCodesRate *limiter
}

// Option настраивает Handler.
type Option func(*Handler)

// WithLogger задаёт логгер для работы вне запросов (очистка сессий) и для WebSocket-хаба.
// По умолчанию берётся logging.Default() на момент создания Handler.
func WithLogger(l *zap.Logger) Option {
	return func(h *Handler) {
		if l != nil {
			h.log = l
		}
	}
}

func New(q *db.Queries, cfg config.Config, opts ...Option) *Handler {
	cfg.ApplyDefaults()
	jwt, err := auth.NewJWT(auth.Options{
		Secret:   []byte(cfg.JWTSecret),
		Issuer:   cfg.JWTIssuer,
		Audience: cfg.JWTAudience,
		TTL:      cfg.AccessTokenTTL,
	})
	if err != nil { // конфигурация проверяется в config.Load; сюда попадаем только при ошибке сборки
		panic(err)
	}
	h := &Handler{
		q:          q,
		cfg:        cfg,
		jwt:        jwt,
		loginRate:  newLimiter(10, 5*time.Minute),
		uploadRate: newLimiter(40, 10*time.Minute),
		dummyHash:  mustHash("dummy-password"),

		chatSearchRate: newLimiter(60, time.Minute),
		chatOpenRate:   newLimiter(30, time.Hour),
		chatReportRate: newLimiter(10, time.Hour),

		recoverRate:       newLimiter(10, 15*time.Minute),
		recoverUserRate:   newLimiter(5, time.Hour),
		recoveryCodesRate: newLimiter(5, time.Hour),
	}
	for _, o := range opts {
		o(h)
	}
	h.log = h.logger()
	h.hub = live.New(q, live.Options{
		OnFinish:       h.onAuctionFinished,
		AllowedOrigins: cfg.WSAllowedOrigins,
		Logger:         h.log,
	})
	return h
}

// logger — логгер для работы вне запросов; без явного WithLogger это logging.Default().
func (h *Handler) logger() *zap.Logger {
	if h.log != nil {
		return h.log
	}
	return logging.Default()
}

// StartLive запускает реалтайм-часть: ставит таймеры завершения на активные лоты.
// Вызывать один раз при старте, после миграций.
func (h *Handler) StartLive(ctx context.Context) error { return h.hub.Start(ctx) }

// StopLive закрывает WebSocket-соединения и останавливает таймеры (при остановке сервера).
func (h *Handler) StopLive() { h.hub.Shutdown() }

/* ---------- ответы ---------- */

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// Статус и заголовки уже отправлены, ответить иначе нельзя. Чаще всего это обрыв
		// соединения клиентом; запроса здесь нет, поэтому пишем логгером по умолчанию.
		logging.Default().With(zap.String("component", logging.ComponentHandler)).
			Warn("failed to write response", zap.Error(err))
	}
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"error": msg, "code": code})
}

// fail переводит ошибку слоя данных в HTTP-ответ.
//
// Неожиданная ошибка (500) не логируется здесь отдельной записью: она запоминается в
// состоянии запроса, и Middleware пишет одну строку с методом, путём, статусом,
// временем и error. Так одна неудача не превращается в две ERROR-записи.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	var ae *model.APIError
	switch {
	case errors.As(err, &ae):
		writeError(w, ae.Status, ae.Code, ae.Message)
	case errors.Is(err, db.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "Не найдено")
	case errors.Is(err, db.ErrCheck):
		// проверки приложения пропустили значение, а ограничение БД — нет (например, гонка при правке)
		writeError(w, http.StatusBadRequest, "validation", "Недопустимые значения параметров")
	case errors.Is(err, context.Canceled):
		// клиент ушёл — отвечать некому
	default:
		if logging.RequestFrom(r.Context()) != nil {
			logging.SetError(r.Context(), err)
		} else { // вызвано не через Middleware (например, в тесте) — пишем сразу
			logging.FromContext(r.Context(), logging.ComponentHandler).Error("internal error", zap.Error(err))
		}
		writeError(w, http.StatusInternalServerError, "internal", "Внутренняя ошибка сервера")
	}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", "Некорректное тело запроса")
		return false
	}
	return true
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

/* ---------- ограничитель попыток входа ---------- */

type limiter struct {
	mu     sync.Mutex
	hits   map[string][]time.Time
	max    int
	window time.Duration
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{hits: map[string][]time.Time{}, max: max, window: window}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	recent := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < l.window {
			recent = append(recent, t)
		}
	}
	if len(recent) >= l.max {
		l.hits[key] = recent
		return false
	}
	l.hits[key] = append(recent, now)
	if len(l.hits) > 10000 { // защита от разрастания карты
		for k, v := range l.hits {
			if len(v) == 0 || now.Sub(v[len(v)-1]) >= l.window {
				delete(l.hits, k)
			}
		}
	}
	return true
}

func (l *limiter) reset(key string) {
	l.mu.Lock()
	delete(l.hits, key)
	l.mu.Unlock()
}

func clientIP(r *http.Request) string {
	if ip := r.Header.Get("X-Real-IP"); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

/* ---------- middleware ---------- */

/* ---------- маршруты ---------- */

func SetupRoutes(mux *http.ServeMux, h *Handler) {
	mux.HandleFunc("GET /health", h.Health)
	mux.HandleFunc("GET /api/time", h.ServerTime)
	mux.HandleFunc("GET /api/ws", h.WS)

	mux.HandleFunc("POST /api/auth/register", h.Register)
	mux.HandleFunc("POST /api/auth/login", h.Login)
	mux.HandleFunc("POST /api/auth/refresh", h.Refresh)
	mux.HandleFunc("POST /api/auth/logout", h.Logout)
	mux.HandleFunc("POST /api/auth/logout-all", h.LogoutAll)
	mux.HandleFunc("POST /api/auth/recover", h.Recover)
	mux.HandleFunc("GET /api/auth/me", h.authed(h.Me))

	mux.HandleFunc("PUT /api/me/profile", h.authed(h.UpdateProfile))
	mux.HandleFunc("PUT /api/me/username", h.authed(h.ChangeUsername))
	mux.HandleFunc("PUT /api/me/password", h.authed(h.ChangePassword))
	mux.HandleFunc("GET /api/me/stats", h.authed(h.MyStats))
	mux.HandleFunc("GET /api/me/rating", h.authed(h.MyRating))
	mux.HandleFunc("GET /api/me/recovery-codes", h.authed(h.RecoveryStatus))
	mux.HandleFunc("POST /api/me/recovery-codes", h.authed(h.RegenerateRecoveryCodes))
	mux.HandleFunc("GET /api/me/lots", h.authed(h.MyLots))
	mux.HandleFunc("GET /api/me/bids", h.authed(h.MyBidLots))

	mux.HandleFunc("GET /api/lots", h.ListLots)
	mux.HandleFunc("GET /api/users/{id}", h.PublicProfile)
	mux.HandleFunc("POST /api/lots", h.authed(h.CreateLot))
	mux.HandleFunc("GET /api/lots/random", h.RandomLot)
	mux.HandleFunc("GET /api/lots/{id}", h.GetLot)
	mux.HandleFunc("PUT /api/lots/{id}", h.authed(h.EditLot))
	mux.HandleFunc("DELETE /api/lots/{id}", h.authed(h.CancelLot))
	mux.HandleFunc("GET /api/lots/{id}/similar", h.SimilarLots)
	mux.HandleFunc("GET /api/lots/{id}/bids", h.GetLotBids)
	mux.HandleFunc("POST /api/lots/{id}/bids", h.authed(h.PlaceBid))
	mux.HandleFunc("POST /api/lots/{id}/deal/confirm", h.authed(h.ConfirmDeal))
	mux.HandleFunc("PUT /api/lots/{id}/images", h.authed(h.SetLotImages))

	mux.HandleFunc("POST /api/uploads", h.authed(h.Upload))
	mux.HandleFunc("GET /uploads/{name}", h.ServeUpload)

	mux.HandleFunc("GET /api/categories", h.GetCategories)
	mux.HandleFunc("GET /api/dorms", h.GetDorms)

	setupChatRoutes(mux, h)
	setupNotificationRoutes(mux, h)
	setupComplaintRoutes(mux, h)
	setupAdminRoutes(mux, h)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "Такого метода нет")
	})
}

func (h *Handler) Health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := h.q.Ping(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "db unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// ServerTime нужен фронтенду, чтобы считать таймеры по серверным часам, а не по часам клиента.
func (h *Handler) ServerTime(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]int64{"now": time.Now().UnixMilli()})
}

func (h *Handler) GetCategories(w http.ResponseWriter, r *http.Request) {
	cats, err := h.q.GetCategories(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, cats)
}

func (h *Handler) GetDorms(w http.ResponseWriter, r *http.Request) {
	dorms, err := h.q.GetDorms(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dorms)
}
