package isbn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// RSL — электронный каталог Российской государственной библиотеки (search.rsl.ru).
//
// Открытого API у каталога нет, поэтому повторяем то, что делает сам сайт:
//  1. GET  /ru/search            — получаем cookie сессии и CSRF-токен (сайт на Yii2);
//  2. POST /site/ajax-search     — ищем по ISBN, в ответе JSON с HTML списка записей;
//  3. GET  /ru/record/{id}       — страница записи, в ней полная MARC21-запись таблицей.
//
// MARC21 — стандартный формат библиотечных каталогов: поле 245 — заглавие, 100 — автор,
// 260/264 — издательство и год, 300 — объём, 490 — серия и т.д. Разбираем его, а не
// «красивый» текст: так надёжнее.
//
// Сайт может поменять вёрстку — тогда источник начнёт возвращать ошибку, а остальные
// источники продолжат работать.
type RSL struct {
	BaseURL string // https://search.rsl.ru

	client *http.Client
	mu     sync.Mutex
	token  string
	gotAt  time.Time
}

func NewRSL(baseURL string, timeout time.Duration) *RSL {
	jar, _ := cookiejar.New(nil)
	return &RSL{BaseURL: baseURL, client: &http.Client{Timeout: timeout, Jar: jar}}
}

func (p *RSL) Name() string { return "rsl" }

const rslMaxRecords = 3 // сколько записей-кандидатов открывать (у переизданий один ISBN)

func (p *RSL) Lookup(ctx context.Context, isbn13 string) (*Info, error) {
	ids, err := p.search(ctx, isbn13)
	if err != nil {
		return nil, err
	}
	for i, id := range ids {
		if i >= rslMaxRecords {
			break
		}
		page, err := p.get(ctx, "/ru/record/"+url.PathEscape(id))
		if err != nil {
			return nil, err
		}
		rec := parseMARCTable(page)
		if len(rec) == 0 {
			return nil, errors.New("rsl: на странице записи не найдена MARC-таблица (сменилась вёрстка?)")
		}
		if !rec.hasISBN(isbn13) {
			continue
		}
		info := marcToInfo(rec)
		if info.Title == "" {
			continue
		}
		info.ISBN = isbn13
		return info, nil
	}
	return nil, nil
}

// search возвращает id записей, в описании которых есть искомый ISBN.
func (p *RSL) search(ctx context.Context, isbn13 string) ([]string, error) {
	for attempt := 0; attempt < 2; attempt++ {
		token, err := p.csrf(ctx, attempt > 0)
		if err != nil {
			return nil, err
		}
		form := url.Values{
			"_csrf":                    {token},
			"SearchFilterForm[search]": {isbn13},
			"SearchFilterForm[page]":   {"1"},
			"SearchFilterForm[sortby]": {"default"},
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost,
			p.BaseURL+"/site/ajax-search?language=ru", strings.NewReader(form.Encode()))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		req.Header.Set("User-Agent", userAgent)
		resp, err := p.client.Do(req)
		if err != nil {
			return nil, err
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusBadRequest && attempt == 0 {
			continue // токен устарел — берём новый и повторяем один раз
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("rsl: поиск ответил HTTP %d", resp.StatusCode)
		}
		var res struct {
			Content string `json:"content"`
		}
		if err := json.Unmarshal(body, &res); err != nil {
			return nil, fmt.Errorf("rsl: неожиданный ответ поиска: %w", err)
		}
		return matchingRecordIDs(res.Content, isbn13), nil
	}
	return nil, errors.New("rsl: сайт отклонил CSRF-токен")
}

var csrfRe = regexp.MustCompile(`<meta name="csrf-token" content="([^"]+)"`)

// csrf берёт токен со страницы поиска и держит его 20 минут.
func (p *RSL) csrf(ctx context.Context, refresh bool) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !refresh && p.token != "" && time.Since(p.gotAt) < 20*time.Minute {
		return p.token, nil
	}
	page, err := p.get(ctx, "/ru/search")
	if err != nil {
		return "", err
	}
	m := csrfRe.FindStringSubmatch(page)
	if m == nil {
		return "", errors.New("rsl: не найден CSRF-токен на странице поиска")
	}
	p.token, p.gotAt = html.UnescapeString(m[1]), time.Now()
	return p.token, nil
}

func (p *RSL) get(ctx context.Context, path string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.BaseURL+path, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := p.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("rsl: %s ответил HTTP %d", path, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return string(b), err
}

// ---------- разбор списка результатов ----------

var (
	mainInfoRe = regexp.MustCompile(`class="js-item-maininfo" data-id="(\d+)">([\s\S]*?)</span>`)
	isbnTextRe = regexp.MustCompile(`(?i)ISBN\s*([0-9Xx][0-9Xx\- ]{8,20}[0-9Xx])`)
	tagRe      = regexp.MustCompile(`<[^>]+>`)
)

// matchingRecordIDs оставляет только записи, где ISBN совпадает точно:
// поиск РГБ полнотекстовый и на «9780000000002» найдёт что-нибудь с нулями.
func matchingRecordIDs(content, isbn13 string) []string {
	var ids []string
	seen := map[string]bool{}
	for _, m := range mainInfoRe.FindAllStringSubmatch(content, -1) {
		id, text := m[1], html.UnescapeString(tagRe.ReplaceAllString(m[2], ""))
		if seen[id] {
			continue
		}
		for _, im := range isbnTextRe.FindAllStringSubmatch(text, -1) {
			if n, err := Normalize(im[1]); err == nil && n == isbn13 {
				seen[id] = true
				ids = append(ids, id)
				break
			}
		}
	}
	return ids
}

// ---------- разбор MARC21 ----------

type marcField struct {
	Tag  string
	Ind  string
	Subs [][2]string // код подполя, значение
}

type marcRecord []marcField

func (r marcRecord) first(tag, code string) string {
	for _, f := range r {
		if f.Tag == tag {
			for _, s := range f.Subs {
				if s[0] == code {
					return s[1]
				}
			}
		}
	}
	return ""
}

func (r marcRecord) control(tag string) string {
	for _, f := range r {
		if f.Tag == tag {
			return f.Ind
		}
	}
	return ""
}

func (f marcField) sub(code string) string {
	for _, s := range f.Subs {
		if s[0] == code {
			return s[1]
		}
	}
	return ""
}

func (r marcRecord) hasISBN(isbn13 string) bool {
	for _, f := range r {
		if f.Tag != "020" {
			continue
		}
		for _, s := range f.Subs {
			if s[0] != "a" {
				continue
			}
			// "978-5-17-078828-6" или "978-5-17-078828-6 (в пер.)"
			for _, m := range isbnTokenRe.FindAllString(s[1], -1) {
				if n, err := Normalize(m); err == nil && n == isbn13 {
					return true
				}
			}
		}
	}
	return false
}

var (
	isbnTokenRe = regexp.MustCompile(`[0-9Xx][0-9Xx\-]{8,20}`)
	marcBlockRe = regexp.MustCompile(`(?s)id="marc-rec".*?</table>`)
	marcRowRe   = regexp.MustCompile(`(?s)<tr[^>]*>\s*<td[^>]*>(.*?)</td>\s*<td[^>]*>(.*?)</td>\s*</tr>`)
	subfieldRe  = regexp.MustCompile(`<strong>\$(\w)</strong>(?:&nbsp;|\s)*`)
	brRe        = regexp.MustCompile(`<br\s*/?>`)
)

// parseMARCTable разбирает таблицу MARC со страницы записи:
// | 245 | <strong>00</strong><br/><strong>$a</strong>&nbsp;Поллианна<br/><strong>$b</strong>&nbsp;… |
func parseMARCTable(page string) marcRecord {
	block := marcBlockRe.FindString(page)
	if block == "" {
		return nil
	}
	var rec marcRecord
	for _, row := range marcRowRe.FindAllStringSubmatch(block, -1) {
		tag := strings.TrimSpace(tagRe.ReplaceAllString(row[1], ""))
		cell := subfieldRe.ReplaceAllString(row[2], "\x1f$1")
		cell = brRe.ReplaceAllString(cell, "")
		cell = html.UnescapeString(tagRe.ReplaceAllString(cell, ""))
		parts := strings.Split(cell, "\x1f")
		f := marcField{Tag: tag, Ind: strings.TrimSpace(parts[0])}
		for _, p := range parts[1:] {
			if p == "" {
				continue
			}
			f.Subs = append(f.Subs, [2]string{p[:1], strings.TrimSpace(p[1:])})
		}
		rec = append(rec, f)
	}
	return rec
}

// Коды языков MARC (ISO 639-2) → двухбуквенные, как в остальной библиотеке.
var marcLang = map[string]string{
	"rus": "ru", "eng": "en", "ger": "de", "deu": "de", "fre": "fr", "fra": "fr",
	"ukr": "uk", "bel": "be", "spa": "es", "ita": "it", "pol": "pl", "chi": "zh", "jpn": "ja",
}

var (
	seriesPrefixRe = regexp.MustCompile(`^(?i)(серия|сер\.)\s*`)
	firstNumberRe  = regexp.MustCompile(`\d+`)
)

func marcToInfo(r marcRecord) *Info {
	info := &Info{
		Title:     cleanISBD(r.first("245", "a")),
		Publisher: cleanISBD(firstNonEmpty(r.first("260", "b"), r.first("264", "b"))),
		Year:      parseYear(firstNonEmpty(r.first("260", "c"), r.first("264", "c"))),
	}
	// Подзаголовок в квадратных скобках — пометка каталогизатора («[роман : для 6+]»), не берём.
	if sub := cleanISBD(r.first("245", "b")); sub != "" && !(strings.HasPrefix(sub, "[") && strings.HasSuffix(sub, "]")) {
		info.Subtitle = sub
	}
	if a := r.first("100", "a"); a != "" {
		info.Authors = append(info.Authors, personName(a))
	}
	for _, f := range r {
		if f.Tag != "700" || f.sub("a") == "" {
			continue
		}
		role := strings.ToLower(f.sub("4") + " " + f.sub("e"))
		switch {
		case strings.Contains(role, "trl") || strings.Contains(role, "пер"):
			info.Translators = append(info.Translators, personName(f.sub("a")))
		case strings.Contains(role, "aut") || strings.Contains(role, "авт"):
			info.Authors = append(info.Authors, personName(f.sub("a")))
		}
	}
	if m := firstNumberRe.FindString(r.first("300", "a")); m != "" {
		var n int
		fmt.Sscan(m, &n)
		info.Pages = intPtr(n)
	}
	if s := r.first("490", "a"); s != "" {
		s = seriesPrefixRe.ReplaceAllString(cleanISBD(s), "")
		info.Series = strings.Trim(s, `"«»“”„ `)
		info.SeriesNumber = cleanISBD(r.first("490", "v"))
	}
	lang := r.first("041", "a")
	if lang == "" {
		if f008 := r.control("008"); len(f008) >= 38 {
			lang = f008[35:38]
		}
	}
	info.Language = marcLang[strings.ToLower(lang)]
	for _, f := range r {
		if f.Tag == "650" && f.sub("a") != "" && len(info.Genres) < 3 {
			info.Genres = append(info.Genres, cleanISBD(f.sub("a")))
		}
	}
	info.Description = cleanISBD(r.first("520", "a"))
	return info
}

// cleanISBD убирает знаки ISBD-пунктуации на концах: «Поллианна :» → «Поллианна».
func cleanISBD(s string) string {
	return strings.TrimSpace(strings.TrimRight(strings.TrimSpace(s), " :;/=,"))
}

// personName: «Ролинг, Джоан К.» → «Джоан К. Ролинг» (как пишут на обложке).
func personName(s string) string {
	s = cleanISBD(s)
	last, first, ok := strings.Cut(s, ",")
	if !ok {
		return s
	}
	return strings.TrimSpace(first) + " " + strings.TrimSpace(last)
}
