package isbn

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestNormalize(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"978-5-17-090630-7", "9785170906307", true}, // ISBN-13 с дефисами
		{"5-17-090630-X", "", false},                 // неверная контрольная цифра
		{"0-306-40615-2", "9780306406157", true},     // ISBN-10 → 13
		{"080442957X", "9780804429573", true},        // X в конце
		{"9780306406158", "", false},                 // опечатка
		{"12345", "", false},
		{"978030640615a", "", false},
	}
	for _, c := range cases {
		got, err := Normalize(c.in)
		if (err == nil) != c.ok || got != c.want {
			t.Errorf("Normalize(%q) = %q, %v; ждали %q, ok=%v", c.in, got, err, c.want, c.ok)
		}
	}
}

func TestTo10(t *testing.T) {
	if got, ok := To10("9780804429573"); !ok || got != "080442957X" {
		t.Fatalf("To10 = %q %v", got, ok)
	}
	if _, ok := To10("9791234567896"); ok {
		t.Fatal("979 не переводится в ISBN-10")
	}
}

func TestMerge(t *testing.T) {
	y := 2001
	a := &Info{Title: "Война и мир", Sources: []string{"google"}}
	b := &Info{Title: "War and Peace", Authors: []string{"Лев Толстой"}, Year: &y, Sources: []string{"openlibrary"}}
	m := Merge(nil, a, b)
	if m.Title != "Война и мир" || len(m.Authors) != 1 || m.Year == nil || *m.Year != 2001 {
		t.Fatalf("неверное слияние: %+v", m)
	}
	if len(m.Sources) != 2 {
		t.Fatalf("источники: %v", m.Sources)
	}
	if Merge(nil, nil) != nil {
		t.Fatal("пустое слияние должно давать nil")
	}
}

func TestProviders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/books":
			w.Write([]byte(`{"ISBN:9785170906307":{"title":"Мастер и Маргарита","authors":[{"name":"Михаил Булгаков"}],
				"publishers":[{"name":"АСТ"}],"publish_date":"May 2015","number_of_pages":480,
				"cover":{"large":"https://covers.openlibrary.org/b/id/1-L.jpg"}}}`))
		case "/books/v1/volumes":
			w.Write([]byte(`{"totalItems":2,"items":[
				{"volumeInfo":{"title":"Чужая книга","industryIdentifiers":[{"type":"ISBN_13","identifier":"9780000000002"}]}},
				{"volumeInfo":{"title":"Мастер и Маргарита","language":"ru","description":"Роман",
				 "imageLinks":{"thumbnail":"http://books.google.com/x.jpg"},
				 "industryIdentifiers":[{"type":"ISBN_13","identifier":"9785170906307"}]}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ol := &OpenLibrary{BaseURL: srv.URL, Client: srv.Client()}
	gb := &GoogleBooks{BaseURL: srv.URL, Client: srv.Client()}
	svc := NewService([]Provider{gb, ol}, 2*time.Second, time.Hour)

	info, err := svc.Lookup(context.Background(), "9785170906307")
	if err != nil || info == nil {
		t.Fatalf("Lookup: %v %v", info, err)
	}
	if info.Language != "ru" || info.Description != "Роман" {
		t.Errorf("поля Google не взяты: %+v", info)
	}
	if len(info.Authors) != 1 || info.Authors[0] != "Михаил Булгаков" || info.Pages == nil || *info.Pages != 480 {
		t.Errorf("поля Open Library не дозаполнены: %+v", info)
	}
	if info.Year == nil || *info.Year != 2015 {
		t.Errorf("год: %v", info.Year)
	}
	if info.CoverURL != "https://books.google.com/x.jpg" {
		t.Errorf("обложка: %s", info.CoverURL)
	}

	none, err := svc.Lookup(context.Background(), "9780306406157")
	if err != nil || none != nil {
		t.Fatalf("ожидали «не найдено»: %v %v", none, err)
	}
}

func TestAllSourcesDown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", 500)
	}))
	defer srv.Close()
	svc := NewService([]Provider{&OpenLibrary{BaseURL: srv.URL, Client: srv.Client()}}, time.Second, time.Hour)
	if _, err := svc.Lookup(context.Background(), "9780306406157"); err != ErrUnavailable {
		t.Fatalf("ждали ErrUnavailable, получили %v", err)
	}
	if _, ok := svc.cache.get("9780306406157"); ok {
		t.Fatal("сбой не должен кэшироваться")
	}
}
