package isbn

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Info — найденные сведения о книге. Поля совпадают с полями книги в catalog-service,
// чтобы веб-интерфейс мог сразу подставить их в форму.
type Info struct {
	ISBN         string   `json:"isbn"`
	Title        string   `json:"title"`
	Subtitle     string   `json:"subtitle"`
	Authors      []string `json:"authors"`
	Translators  []string `json:"translators"`
	Series       string   `json:"series"`
	SeriesNumber string   `json:"series_number"`
	Publisher    string   `json:"publisher"`
	Year         *int     `json:"year"`
	Pages        *int     `json:"pages"`
	Language     string   `json:"language"`
	Description  string   `json:"description"`
	CoverURL     string   `json:"cover_url"`
	Genres       []string `json:"genres"`
	Sources      []string `json:"sources"` // какие источники что-то нашли
}

// Provider — один открытый источник. Возвращает (nil, nil), если книга не найдена.
type Provider interface {
	Name() string
	Lookup(ctx context.Context, isbn13 string) (*Info, error)
}

const userAgent = "HomeLibrary/0.1 (personal home library; +https://github.com/)"

func getJSON(ctx context.Context, client *http.Client, u string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(v)
}

var yearRe = regexp.MustCompile(`\b(1[5-9]\d\d|20\d\d)\b`)

func parseYear(s string) *int {
	m := yearRe.FindString(s)
	if m == "" {
		return nil
	}
	y, _ := strconv.Atoi(m)
	return &y
}

func intPtr(n int) *int {
	if n <= 0 {
		return nil
	}
	return &n
}

// ---------- Open Library ----------

type OpenLibrary struct {
	BaseURL string // https://openlibrary.org
	Client  *http.Client
}

func (p *OpenLibrary) Name() string { return "openlibrary" }

func (p *OpenLibrary) Lookup(ctx context.Context, isbn13 string) (*Info, error) {
	key := "ISBN:" + isbn13
	u := p.BaseURL + "/api/books?format=json&jscmd=data&bibkeys=" + url.QueryEscape(key)
	var resp map[string]struct {
		Title         string `json:"title"`
		Subtitle      string `json:"subtitle"`
		PublishDate   string `json:"publish_date"`
		NumberOfPages int    `json:"number_of_pages"`
		Authors       []struct {
			Name string `json:"name"`
		} `json:"authors"`
		Publishers []struct {
			Name string `json:"name"`
		} `json:"publishers"`
		Subjects []struct {
			Name string `json:"name"`
		} `json:"subjects"`
		Cover struct {
			Medium string `json:"medium"`
			Large  string `json:"large"`
		} `json:"cover"`
		Notes any `json:"notes"` // бывает строкой или объектом
	}
	if err := getJSON(ctx, p.Client, u, &resp); err != nil {
		return nil, err
	}
	d, ok := resp[key]
	if !ok || d.Title == "" {
		return nil, nil
	}
	info := &Info{
		ISBN:     isbn13,
		Title:    d.Title,
		Subtitle: d.Subtitle,
		Year:     parseYear(d.PublishDate),
		Pages:    intPtr(d.NumberOfPages),
		CoverURL: firstNonEmpty(d.Cover.Large, d.Cover.Medium),
	}
	for _, a := range d.Authors {
		info.Authors = append(info.Authors, a.Name)
	}
	if len(d.Publishers) > 0 {
		info.Publisher = d.Publishers[0].Name
	}
	for i, s := range d.Subjects {
		if i >= 5 {
			break
		}
		info.Genres = append(info.Genres, s.Name)
	}
	if n, ok := d.Notes.(string); ok {
		info.Description = n
	}
	return info, nil
}

// ---------- Google Books ----------

type GoogleBooks struct {
	BaseURL string // https://www.googleapis.com
	APIKey  string // не обязателен; без ключа действует небольшой дневной лимит
	Client  *http.Client
}

func (p *GoogleBooks) Name() string { return "google" }

func (p *GoogleBooks) Lookup(ctx context.Context, isbn13 string) (*Info, error) {
	q := url.Values{"q": {"isbn:" + isbn13}}
	if p.APIKey != "" {
		q.Set("key", p.APIKey)
	}
	var resp struct {
		TotalItems int `json:"totalItems"`
		Items      []struct {
			VolumeInfo struct {
				Title               string   `json:"title"`
				Subtitle            string   `json:"subtitle"`
				Authors             []string `json:"authors"`
				Publisher           string   `json:"publisher"`
				PublishedDate       string   `json:"publishedDate"`
				Description         string   `json:"description"`
				PageCount           int      `json:"pageCount"`
				Categories          []string `json:"categories"`
				Language            string   `json:"language"`
				IndustryIdentifiers []struct {
					Type       string `json:"type"`
					Identifier string `json:"identifier"`
				} `json:"industryIdentifiers"`
				ImageLinks struct {
					Thumbnail string `json:"thumbnail"`
				} `json:"imageLinks"`
			} `json:"volumeInfo"`
		} `json:"items"`
	}
	if err := getJSON(ctx, p.Client, p.BaseURL+"/books/v1/volumes?"+q.Encode(), &resp); err != nil {
		return nil, err
	}
	isbn10, _ := To10(isbn13)
	for _, it := range resp.Items {
		v := it.VolumeInfo
		// Google иногда возвращает «похожие» книги — берём только точное совпадение ISBN.
		match := false
		for _, id := range v.IndustryIdentifiers {
			if id.Identifier == isbn13 || (isbn10 != "" && id.Identifier == isbn10) {
				match = true
			}
		}
		if !match || v.Title == "" {
			continue
		}
		return &Info{
			ISBN:        isbn13,
			Title:       v.Title,
			Subtitle:    v.Subtitle,
			Authors:     v.Authors,
			Publisher:   v.Publisher,
			Year:        parseYear(v.PublishedDate),
			Pages:       intPtr(v.PageCount),
			Language:    v.Language,
			Description: v.Description,
			CoverURL:    strings.Replace(v.ImageLinks.Thumbnail, "http://", "https://", 1),
			Genres:      v.Categories,
		}, nil
	}
	return nil, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
