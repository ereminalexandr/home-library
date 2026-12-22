// Package access — сервис доступа по устройствам.
//
// Идея: при первом входе браузер получает случайный токен в cookie,
// а в таблице devices появляется запись с именем устройства.
// Режим ACCESS_MODE определяет, разрешено ли новое устройство сразу:
//
//	open      — да (удобно, пока сервис доступен только дома);
//	whitelist — нет, запись создаётся с allowed=false и ждёт одобрения.
//
// Уже зарегистрированные устройства при смене режима сохраняют свой allowed,
// поэтому «все, кто входил дома» продолжат работать и из интернета.
//
// Проверку каждого запроса к API делает Traefik через forwardAuth: он вызывает
// GET /auth/check и пропускает запрос дальше только при ответе 2xx.
package access

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/home/library/internal/platform"
)

//go:embed migrations/*.sql
var Migrations embed.FS

const (
	ModeOpen      = "open"
	ModeWhitelist = "whitelist"
)

type Config struct {
	Mode         string        // open | whitelist
	CookieName   string        // имя cookie с токеном устройства
	CookieSecure bool          // true, когда сервис работает по HTTPS
	MaxPending   int           // сколько неодобренных устройств допускаем (защита от спама)
	TouchEvery   time.Duration // как часто обновлять last_seen_at
}

type Service struct {
	db  *sql.DB
	cfg Config

	mu      sync.Mutex
	touched map[string]time.Time // device id -> когда последний раз обновляли last_seen_at
}

func New(db *sql.DB, cfg Config) *Service {
	if cfg.CookieName == "" {
		cfg.CookieName = "lib_device"
	}
	if cfg.MaxPending == 0 {
		cfg.MaxPending = 50
	}
	if cfg.TouchEvery == 0 {
		cfg.TouchEvery = time.Minute
	}
	return &Service{db: db, cfg: cfg, touched: map[string]time.Time{}}
}

type Device struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Allowed    bool      `json:"allowed"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
}

func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /auth/check", s.check)
	mux.HandleFunc("GET /auth/me", platform.Wrap(s.me))
	mux.HandleFunc("PATCH /auth/me", platform.Wrap(s.rename))
	mux.HandleFunc("POST /auth/register", platform.Wrap(s.register))
}

// ---------- обработчики ----------

// check вызывается Traefik'ом на каждый запрос к /api.
func (s *Service) check(w http.ResponseWriter, r *http.Request) {
	dev, err := s.deviceFromRequest(r)
	switch {
	case errors.Is(err, errNoDevice):
		platform.WriteJSON(w, http.StatusUnauthorized, map[string]any{
			"error": platform.NewError(401, "device_unknown", "устройство не зарегистрировано")})
		return
	case err != nil:
		platform.WriteError(w, r, err)
		return
	}
	if !dev.Allowed {
		platform.WriteJSON(w, http.StatusForbidden, map[string]any{
			"error": platform.NewError(403, "device_pending", "устройство ждёт одобрения")})
		return
	}
	s.touch(r.Context(), dev.ID, clientIP(r))
	w.Header().Set(platform.HeaderDeviceID, dev.ID)
	// Имя кодируем: в HTTP-заголовках допустим только ASCII, а имена бывают русскими.
	w.Header().Set(platform.HeaderDeviceName, url.PathEscape(dev.Name))
	w.WriteHeader(http.StatusOK)
}

type meResponse struct {
	Mode       string  `json:"mode"`
	Registered bool    `json:"registered"`
	Device     *Device `json:"device,omitempty"`
}

func (s *Service) me(w http.ResponseWriter, r *http.Request) error {
	dev, err := s.deviceFromRequest(r)
	if errors.Is(err, errNoDevice) {
		platform.WriteJSON(w, 200, meResponse{Mode: s.cfg.Mode})
		return nil
	}
	if err != nil {
		return err
	}
	platform.WriteJSON(w, 200, meResponse{Mode: s.cfg.Mode, Registered: true, Device: dev})
	return nil
}

type nameRequest struct {
	Name string `json:"name"`
}

func (s *Service) register(w http.ResponseWriter, r *http.Request) error {
	var req nameRequest
	if err := platform.DecodeJSON(r, &req); err != nil {
		return err
	}
	name, err := cleanName(req.Name)
	if err != nil {
		return err
	}

	// Если устройство уже зарегистрировано — просто вернуть его.
	if dev, err := s.deviceFromRequest(r); err == nil {
		platform.WriteJSON(w, 200, meResponse{Mode: s.cfg.Mode, Registered: true, Device: dev})
		return nil
	} else if !errors.Is(err, errNoDevice) {
		return err
	}

	allowed := s.cfg.Mode == ModeOpen
	if !allowed {
		var pending int
		if err := s.db.QueryRowContext(r.Context(),
			`SELECT count(*) FROM devices WHERE NOT allowed`).Scan(&pending); err != nil {
			return err
		}
		if pending >= s.cfg.MaxPending {
			return platform.NewError(http.StatusTooManyRequests, "too_many_pending",
				"слишком много устройств ждут одобрения")
		}
	}

	token, err := newToken()
	if err != nil {
		return err
	}
	ip := clientIP(r)
	dev := &Device{Name: name, Allowed: allowed}
	err = s.db.QueryRowContext(r.Context(), `
		INSERT INTO devices (token_hash, name, allowed, user_agent, first_ip, last_ip)
		VALUES ($1, $2, $3, $4, $5, $5)
		RETURNING id, created_at, last_seen_at`,
		hashToken(token), name, allowed, truncate(r.UserAgent(), 300), ip,
	).Scan(&dev.ID, &dev.CreatedAt, &dev.LastSeenAt)
	if err != nil {
		return err
	}

	http.SetCookie(w, &http.Cookie{
		Name:     s.cfg.CookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   10 * 365 * 24 * 3600, // ~10 лет
		HttpOnly: true,                 // недоступна JavaScript'у — сложнее украсть через XSS
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	platform.WriteJSON(w, http.StatusCreated, meResponse{Mode: s.cfg.Mode, Registered: true, Device: dev})
	return nil
}

func (s *Service) rename(w http.ResponseWriter, r *http.Request) error {
	dev, err := s.deviceFromRequest(r)
	if errors.Is(err, errNoDevice) {
		return platform.NewError(401, "device_unknown", "устройство не зарегистрировано")
	}
	if err != nil {
		return err
	}
	if !dev.Allowed {
		return platform.NewError(403, "device_pending", "устройство ждёт одобрения")
	}
	var req nameRequest
	if err := platform.DecodeJSON(r, &req); err != nil {
		return err
	}
	name, err := cleanName(req.Name)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(r.Context(), `UPDATE devices SET name=$1 WHERE id=$2`, name, dev.ID); err != nil {
		return err
	}
	dev.Name = name
	platform.WriteJSON(w, 200, meResponse{Mode: s.cfg.Mode, Registered: true, Device: dev})
	return nil
}

// ---------- вспомогательное ----------

var errNoDevice = errors.New("no device")

func (s *Service) deviceFromRequest(r *http.Request) (*Device, error) {
	c, err := r.Cookie(s.cfg.CookieName)
	if err != nil || c.Value == "" {
		return nil, errNoDevice
	}
	d := &Device{}
	err = s.db.QueryRowContext(r.Context(), `
		SELECT id, name, allowed, created_at, last_seen_at FROM devices WHERE token_hash=$1`,
		hashToken(c.Value)).Scan(&d.ID, &d.Name, &d.Allowed, &d.CreatedAt, &d.LastSeenAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNoDevice
	}
	return d, err
}

// touch обновляет last_seen_at не чаще раза в TouchEvery, чтобы не писать в базу на каждый запрос.
func (s *Service) touch(ctx context.Context, id, ip string) {
	now := time.Now()
	s.mu.Lock()
	last, ok := s.touched[id]
	if ok && now.Sub(last) < s.cfg.TouchEvery {
		s.mu.Unlock()
		return
	}
	s.touched[id] = now
	s.mu.Unlock()
	_, _ = s.db.ExecContext(ctx, `UPDATE devices SET last_seen_at=now(), last_ip=$2 WHERE id=$1`, id, ip)
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func cleanName(n string) (string, error) {
	n = strings.TrimSpace(n)
	if n == "" {
		return "", platform.NewError(400, "name_required", "укажите имя устройства")
	}
	if utf8.RuneCountInString(n) > 60 {
		return "", platform.NewError(400, "name_too_long", "имя устройства длиннее 60 символов")
	}
	return n, nil
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

// clientIP берёт адрес клиента из X-Forwarded-For (его ставит Traefik), иначе — адрес соединения.
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		return strings.TrimSpace(strings.Split(xff, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
