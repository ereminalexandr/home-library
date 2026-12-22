package catalog

import (
	"context"
	"errors"
	"testing"

	"github.com/home/library/internal/platform"
)

type fakePhotos struct {
	have map[string]bool
	err  error
}

func (f fakePhotos) Exists(_ context.Context, id string) (bool, error) { return f.have[id], f.err }
func (f fakePhotos) Delete(context.Context, string) error              { return f.err }

func TestCheckPhotos(t *testing.T) {
	const a, b = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	p := func(s string) *string { return &s }
	down := errors.New("нет связи")

	for name, c := range map[string]struct {
		in     BookInput
		old    *Book
		photos fakePhotos
		code   string // "" — ошибки быть не должно
	}{
		"без фото": {photos: fakePhotos{err: down}},
		"пустая строка — это без фото":  {in: BookInput{CoverPhotoID: p("")}},
		"загруженное фото":              {in: BookInput{CoverPhotoID: p(a)}, photos: fakePhotos{have: map[string]bool{a: true}}},
		"фото не загружено":             {in: BookInput{SpinePhotoID: p(a)}, code: "photo_not_found"},
		"не id":                         {in: BookInput{SpinePhotoID: p("../x")}, code: "bad_photo_id"},
		"media лежит, фото новое":       {in: BookInput{CoverPhotoID: p(b)}, photos: fakePhotos{err: down}, code: "media_unavailable"},
		"media лежит, фото не менялось": {in: BookInput{CoverPhotoID: p(a)}, old: &Book{BookInput: BookInput{CoverPhotoID: p(a)}}, photos: fakePhotos{err: down}},
	} {
		s := &Service{photos: c.photos}
		err := s.checkPhotos(t.Context(), &c.in, c.old)
		var apiErr *platform.APIError
		errors.As(err, &apiErr)
		if (c.code == "") != (err == nil) || (apiErr != nil && apiErr.Code != c.code) {
			t.Errorf("%s: %v, ждали %q", name, err, c.code)
		}
	}
}
