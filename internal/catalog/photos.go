package catalog

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/home/library/internal/platform"
)

// PhotoStore — вызовы media-service: проверить, что фото загружено, и удалить ненужное.
type PhotoStore interface {
	Exists(ctx context.Context, id string) (bool, error)
	Delete(ctx context.Context, id string) error
}

// checkPhotos проверяет id фотографий. old — книга до изменения (nil для новой):
// уже привязанные фото повторно не проверяем, чтобы книгу можно было править
// (например, переставить на другую полку), даже когда media-service не работает.
func (s *Service) checkPhotos(ctx context.Context, in *BookInput, old *Book) error {
	known := map[string]bool{}
	if old != nil {
		for _, id := range old.photoIDs() {
			known[id] = true
		}
	}
	for _, p := range []**string{&in.CoverPhotoID, &in.SpinePhotoID} {
		if *p != nil && **p == "" {
			*p = nil
		}
		if *p == nil || known[**p] {
			continue
		}
		if !platform.IsUUID(**p) {
			return platform.NewError(400, "bad_photo_id", "неверный id фотографии")
		}
		if s.photos == nil {
			continue
		}
		ok, err := s.photos.Exists(ctx, **p)
		if err != nil {
			slog.Error("media-service", "err", err)
			return platform.NewError(http.StatusBadGateway, "media_unavailable", "сервис фотографий недоступен")
		}
		if !ok {
			return platform.NewError(400, "photo_not_found", "фотография не найдена, загрузите её ещё раз")
		}
	}
	return nil
}

// dropPhotos удаляет файлы, на которые больше не ссылается ни одна книга.
// Книга к этому моменту уже сохранена, поэтому ошибку только пишем в лог: лишний файл
// на диске — меньшее зло, чем отказ пользователю в уже выполненном действии.
func (s *Service) dropPhotos(ctx context.Context, ids []string) {
	if s.photos == nil || len(ids) == 0 {
		return
	}
	// Доводим уборку до конца, даже если телефон уже отключился.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	for _, id := range ids {
		var used bool
		err := s.db.QueryRowContext(ctx,
			`SELECT EXISTS(SELECT 1 FROM books WHERE cover_photo_id=$1 OR spine_photo_id=$1)`, id).Scan(&used)
		if err == nil && !used {
			err = s.photos.Delete(ctx, id)
		}
		if err != nil {
			slog.Warn("не удалось удалить фото", "id", id, "err", err)
		}
	}
}

func (in *BookInput) photoIDs() []string {
	var ids []string
	for _, p := range []*string{in.CoverPhotoID, in.SpinePhotoID} {
		if p != nil {
			ids = append(ids, *p)
		}
	}
	return ids
}

// ---------- клиент media-service ----------

type MediaClient struct {
	BaseURL string // http://media:8080
	HTTP    *http.Client
}

func (c *MediaClient) Exists(ctx context.Context, id string) (bool, error) {
	code, err := c.call(ctx, http.MethodGet, id)
	switch {
	case err != nil:
		return false, err
	case code == http.StatusNoContent:
		return true, nil
	case code == http.StatusNotFound:
		return false, nil
	}
	return false, fmt.Errorf("media ответил %d", code)
}

func (c *MediaClient) Delete(ctx context.Context, id string) error {
	code, err := c.call(ctx, http.MethodDelete, id)
	if err == nil && code != http.StatusNoContent {
		err = fmt.Errorf("media ответил %d", code)
	}
	return err
}

func (c *MediaClient) call(ctx context.Context, method, id string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+"/internal/media/"+id, nil)
	if err != nil {
		return 0, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return resp.StatusCode, nil
}
