package isbn

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

// Фейковый search.rsl.ru: проверяет cookie и CSRF так же, как настоящий (Yii2 отвечает 400 без них).
func fakeRSL(t *testing.T) (*httptest.Server, *atomic.Int32) {
	search, _ := os.ReadFile("testdata/rsl_search.json")
	record, _ := os.ReadFile("testdata/rsl_record.html")
	var tokenRequests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/ru/search":
			tokenRequests.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "_csrf", Value: "cookie-secret", Path: "/"})
			w.Write([]byte(`<html><head><meta name="csrf-param" content="_csrf">
<meta name="csrf-token" content="tok+en==">`))
		case r.URL.Path == "/site/ajax-search" && r.Method == http.MethodPost:
			c, err := r.Cookie("_csrf")
			if err != nil || c.Value != "cookie-secret" || r.FormValue("_csrf") != "tok+en==" {
				http.Error(w, "Bad Request (#400): Не удалось проверить переданные данные.", 400)
				return
			}
			if r.FormValue("SearchFilterForm[search]") != "9785170788286" {
				w.Write([]byte(`{"TotalHits":0,"content":"<div>Результатов: 0</div>"}`))
				return
			}
			w.Write(search)
		case r.URL.Path == "/ru/record/01006636188":
			w.Write(record)
		default:
			t.Errorf("неожиданный запрос %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	return srv, &tokenRequests
}

func TestRSLLookup(t *testing.T) {
	srv, tokens := fakeRSL(t)
	defer srv.Close()
	p := NewRSL(srv.URL, 5*time.Second)

	info, err := p.Lookup(context.Background(), "9785170788286")
	if err != nil || info == nil {
		t.Fatalf("Lookup: %+v, %v", info, err)
	}
	year, pages := 2013, 310
	want := &Info{
		ISBN:        "9785170788286",
		Title:       "Поллианна",
		Authors:     []string{"Элинор Портер"},
		Translators: []string{"Мария Батищева"},
		Series:      "Самые лучшие девочки",
		Publisher:   "ACT",
		Year:        &year,
		Pages:       &pages,
		Language:    "ru",
		Genres:      []string{"Детская литература"},
	}
	if !reflect.DeepEqual(info, want) {
		t.Errorf("\nполучили %+v\nждали    %+v", *info, *want)
	}

	// Второй поиск использует сохранённый токен.
	none, err := p.Lookup(context.Background(), "9780306406157")
	if err != nil || none != nil {
		t.Fatalf("ждали «не найдено»: %+v %v", none, err)
	}
	if tokens.Load() != 1 {
		t.Errorf("токен запрашивали %d раз, ждали 1", tokens.Load())
	}
}

func TestRSLRefreshesExpiredToken(t *testing.T) {
	srv, tokens := fakeRSL(t)
	defer srv.Close()
	p := NewRSL(srv.URL, 5*time.Second)
	p.token, p.gotAt = "устаревший", time.Now() // сервер его не примет
	info, err := p.Lookup(context.Background(), "9785170788286")
	if err != nil || info == nil {
		t.Fatalf("Lookup после обновления токена: %+v %v", info, err)
	}
	if tokens.Load() != 1 {
		t.Errorf("ждали одно обновление токена, было %d", tokens.Load())
	}
}

func TestMatchingRecordIDsIgnoresFuzzyHits(t *testing.T) {
	content := `<span class="js-item-maininfo" data-id="1">Книга; ISBN <b>0-00000-000-0</b></span>
<span class="js-item-maininfo" data-id="2">Другая; ISBN <b>5-17-012345-X</b>, ISBN <b>978-0-306-40615-7</b></span>`
	if got := matchingRecordIDs(content, "9780306406157"); !reflect.DeepEqual(got, []string{"2"}) {
		t.Fatalf("got %v", got)
	}
}

func TestPersonName(t *testing.T) {
	for in, want := range map[string]string{
		"Ролинг, Джоан К.": "Джоан К. Ролинг",
		"Портер, Элинор":   "Элинор Портер",
		"Гомер":            "Гомер",
	} {
		if got := personName(in); got != want {
			t.Errorf("personName(%q) = %q", in, got)
		}
	}
}
