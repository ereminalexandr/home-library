// Package media — сервис фотографий: принимает, уменьшает и отдаёт фото книг.
//
// Сами файлы лежат в объектном хранилище (S3), своей базы у сервиса нет:
// какая фотография к какой книге относится, знает catalog — он хранит id фото.
package media

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/home/library/internal/platform"
)

const maxUpload = 10 << 20 // 10 МБ; интерфейс присылает уже уменьшенные фото, около 0,5 МБ

// Store — где лежат файлы. Интерфейс нужен, чтобы в тестах обойтись без настоящего хранилища.
type Store interface {
	Put(ctx context.Context, key, contentType string, body []byte) error
	Get(ctx context.Context, key string) (io.ReadCloser, int64, error)
	Exists(ctx context.Context, key string) (bool, error)
	Delete(ctx context.Context, key string) error
}

type Service struct {
	store Store
	// Разбор картинки занимает десятки мегабайт. Ограничиваем число одновременных,
	// чтобы под не превысил лимит памяти (Kubernetes такой под убивает: OOMKilled).
	slots chan struct{}
}

func New(store Store) *Service {
	return &Service{store: store, slots: make(chan struct{}, 2)}
}

func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/media", platform.Wrap(s.upload))
	mux.HandleFunc("GET /api/media/{id}", platform.Wrap(s.send(fullKey)))
	mux.HandleFunc("GET /api/media/{id}/thumb", platform.Wrap(s.send(thumbKey)))

	// Внутренний API для catalog — Ingress его наружу не публикует.
	mux.HandleFunc("GET /internal/media/{id}", platform.Wrap(s.exists))
	mux.HandleFunc("DELETE /internal/media/{id}", platform.Wrap(s.remove))
}

func fullKey(id string) string  { return id + "/full.jpg" }
func thumbKey(id string) string { return id + "/thumb.jpg" }

type uploaded struct {
	ID string `json:"id"`
}

// upload: тело запроса — сама картинка (JPEG или PNG), без JSON и форм.
func (s *Service) upload(w http.ResponseWriter, r *http.Request) error {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxUpload))
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		return platform.NewError(http.StatusRequestEntityTooLarge, "file_too_big", "файл больше 10 МБ")
	}
	if err != nil {
		return platform.NewError(400, "upload_failed", "фото загрузилось не полностью, попробуйте ещё раз")
	}

	select {
	case s.slots <- struct{}{}:
	case <-r.Context().Done():
		return r.Context().Err()
	}
	full, thumb, err := prepare(raw)
	<-s.slots
	if err != nil {
		return err
	}

	// Превью пишем первым: наличие фото проверяем по full.jpg, и если он есть — есть и превью.
	id := newID()
	if err := s.store.Put(r.Context(), thumbKey(id), "image/jpeg", thumb); err != nil {
		return storeError(err)
	}
	if err := s.store.Put(r.Context(), fullKey(id), "image/jpeg", full); err != nil {
		return storeError(err)
	}
	platform.WriteJSON(w, http.StatusCreated, uploaded{ID: id})
	return nil
}

func (s *Service) send(key func(string) string) platform.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id := r.PathValue("id")
		if !platform.IsUUID(id) {
			return platform.ErrNotFound
		}
		body, size, err := s.store.Get(r.Context(), key(id))
		if err != nil {
			return storeError(err)
		}
		defer body.Close()
		w.Header().Set("Content-Type", "image/jpeg")
		// Фото под своим id никогда не меняется (новое фото — новый id), поэтому телефон
		// может хранить его год. private — общие прокси кэшировать не должны.
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		if size >= 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		}
		if _, err := io.Copy(w, body); err != nil {
			slog.Debug("фото отдано не полностью", "id", id, "err", err) // обычно закрыли страницу
		}
		return nil
	}
}

func (s *Service) exists(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if !platform.IsUUID(id) {
		return platform.ErrNotFound
	}
	ok, err := s.store.Exists(r.Context(), fullKey(id))
	if err != nil {
		return storeError(err)
	}
	if !ok {
		return platform.ErrNotFound
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if !platform.IsUUID(id) {
		return platform.ErrNotFound
	}
	for _, key := range []string{fullKey(id), thumbKey(id)} {
		if err := s.store.Delete(r.Context(), key); err != nil {
			return storeError(err)
		}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func storeError(err error) error {
	if errors.Is(err, ErrNoObject) {
		return platform.ErrNotFound
	}
	slog.Error("хранилище", "err", err)
	return platform.NewError(http.StatusBadGateway, "storage_unavailable", "хранилище фотографий недоступно")
}

// newID — случайный UUID версии 4.
func newID() string {
	var b [16]byte
	rand.Read(b[:]) //nolint:errcheck // crypto/rand.Read не возвращает ошибок
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
