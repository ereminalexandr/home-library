package platform

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// Заголовки, которые Traefik добавляет к запросу после проверки устройства
// в access-service (см. forwardAuth в deploy/k8s).
const (
	HeaderDeviceID   = "X-Device-Id"
	HeaderDeviceName = "X-Device-Name"
)

// DeviceName — имя устройства, сделавшего запрос (для полей created_by/updated_by).
func DeviceName(r *http.Request) string {
	if n := r.Header.Get(HeaderDeviceName); n != "" {
		// access-service кодирует имя (percent-encoding), т.к. в заголовках допустим только ASCII.
		if dec, err := url.PathUnescape(n); err == nil {
			return dec
		}
		return n
	}
	return "unknown"
}

// APIError — ошибка с HTTP-кодом, которую можно отдать клиенту.
type APIError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *APIError) Error() string { return e.Message }

func NewError(status int, code, msg string) *APIError {
	return &APIError{Status: status, Code: code, Message: msg}
}

var (
	ErrNotFound = NewError(http.StatusNotFound, "not_found", "не найдено")
)

// WriteJSON отдаёт ответ в JSON.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// WriteError превращает ошибку в JSON-ответ. Неизвестные ошибки — 500 без подробностей.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		WriteJSON(w, apiErr.Status, map[string]any{"error": apiErr})
		return
	}
	slog.Error("внутренняя ошибка", "method", r.Method, "path", r.URL.Path, "err", err)
	WriteJSON(w, http.StatusInternalServerError,
		map[string]any{"error": NewError(500, "internal", "внутренняя ошибка сервера")})
}

// DecodeJSON читает тело запроса, запрещая неизвестные поля (ловит опечатки клиента).
func DecodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return NewError(http.StatusBadRequest, "bad_json", "неверный JSON: "+err.Error())
	}
	return nil
}

// HandlerFunc — обработчик, который может вернуть ошибку.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// Wrap превращает HandlerFunc в http.HandlerFunc.
func Wrap(h HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			WriteError(w, r, err)
		}
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Logging пишет в лог каждый запрос (кроме проверок здоровья).
func Logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		next.ServeHTTP(rec, r)
		slog.Info("http", "method", r.Method, "path", r.URL.Path, "status", rec.status,
			"ms", time.Since(start).Milliseconds(), "device", DeviceName(r))
	})
}

// AddHealth регистрирует /healthz (жив ли процесс) и /readyz (готов ли принимать трафик).
// Kubernetes использует их в livenessProbe и readinessProbe.
func AddHealth(mux *http.ServeMux, ready func(ctx context.Context) error) {
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if ready != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if err := ready(ctx); err != nil {
				http.Error(w, "not ready: "+err.Error(), http.StatusServiceUnavailable)
				return
			}
		}
		w.Write([]byte("ok"))
	})
}

// Run запускает HTTP-сервер и корректно останавливает его по SIGTERM —
// именно этот сигнал Kubernetes посылает поду перед удалением.
func Run(addr string, h http.Handler) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           Logging(h),
		ReadHeaderTimeout: 10 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		slog.Info("сервер запущен", "addr", addr)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		slog.Info("получен сигнал остановки, завершаю запросы")
		shCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return srv.Shutdown(shCtx)
	}
}
