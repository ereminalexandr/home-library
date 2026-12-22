package isbn

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/home/library/internal/platform"
)

// Service опрашивает источники параллельно и объединяет ответы:
// поле берётся из первого по приоритету источника, где оно заполнено.
type Service struct {
	providers []Provider // в порядке приоритета
	timeout   time.Duration
	cache     *cache
}

func NewService(providers []Provider, timeout, ttl time.Duration) *Service {
	return &Service{providers: providers, timeout: timeout, cache: newCache(ttl, 5000)}
}

func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/isbn/{isbn}", platform.Wrap(s.lookupHandler))
}

func (s *Service) lookupHandler(w http.ResponseWriter, r *http.Request) error {
	isbn13, err := Normalize(r.PathValue("isbn"))
	if err != nil {
		return platform.NewError(400, "invalid_isbn", "неверный ISBN: проверьте цифры")
	}
	info, err := s.Lookup(r.Context(), isbn13)
	if errors.Is(err, ErrUnavailable) {
		return platform.NewError(http.StatusBadGateway, "sources_unavailable",
			"открытые источники сейчас недоступны — попробуйте позже или заполните вручную")
	}
	if err != nil {
		return err
	}
	if info == nil {
		return platform.NewError(404, "not_found", "книга не найдена в открытых источниках — заполните вручную")
	}
	platform.WriteJSON(w, 200, info)
	return nil
}

// Lookup возвращает nil, если ни один источник книгу не нашёл.
func (s *Service) Lookup(ctx context.Context, isbn13 string) (*Info, error) {
	if v, ok := s.cache.get(isbn13); ok {
		return v, nil
	}

	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	results := make([]*Info, len(s.providers))
	failed := make([]bool, len(s.providers))
	var wg sync.WaitGroup
	for i, p := range s.providers {
		wg.Add(1)
		go func(i int, p Provider) {
			defer wg.Done()
			info, err := p.Lookup(ctx, isbn13)
			if err != nil {
				// Ошибка одного источника не ломает поиск — просто пишем в лог.
				slog.Warn("источник ISBN не ответил", "provider", p.Name(), "isbn", isbn13, "err", err)
				failed[i] = true
				return
			}
			if info != nil {
				info.Sources = []string{p.Name()}
			}
			results[i] = info
		}(i, p)
	}
	wg.Wait()

	merged := Merge(results...)
	if merged == nil && allTrue(failed) {
		// Ни один источник не ответил — это не «книги нет», а сбой сети. Не кэшируем.
		return nil, ErrUnavailable
	}
	s.cache.set(isbn13, merged) // «не найдено» тоже кэшируем, чтобы не долбить источники
	return merged, nil
}

// ErrUnavailable — ни один источник не ответил.
var ErrUnavailable = errors.New("источники ISBN недоступны")

func allTrue(v []bool) bool {
	for _, b := range v {
		if !b {
			return false
		}
	}
	return len(v) > 0
}

// Merge объединяет ответы; первый непустой аргумент имеет наивысший приоритет.
func Merge(infos ...*Info) *Info {
	var out *Info
	for _, in := range infos {
		if in == nil {
			continue
		}
		if out == nil {
			c := *in
			c.Sources = append([]string(nil), in.Sources...)
			out = &c
			continue
		}
		out.Sources = append(out.Sources, in.Sources...)
		fill := func(dst *string, src string) {
			if *dst == "" {
				*dst = src
			}
		}
		fill(&out.Title, in.Title)
		fill(&out.Subtitle, in.Subtitle)
		fill(&out.Publisher, in.Publisher)
		fill(&out.Language, in.Language)
		fill(&out.Description, in.Description)
		fill(&out.CoverURL, in.CoverURL)
		fill(&out.Series, in.Series)
		fill(&out.SeriesNumber, in.SeriesNumber)
		if len(out.Translators) == 0 {
			out.Translators = in.Translators
		}
		if len(out.Authors) == 0 {
			out.Authors = in.Authors
		}
		if len(out.Genres) == 0 {
			out.Genres = in.Genres
		}
		if out.Year == nil {
			out.Year = in.Year
		}
		if out.Pages == nil {
			out.Pages = in.Pages
		}
	}
	return out
}

// ---------- простой кэш в памяти (на этапе 4 заменим на Redis) ----------

type cacheEntry struct {
	info    *Info
	expires time.Time
}

type cache struct {
	mu      sync.Mutex
	ttl     time.Duration
	max     int
	entries map[string]cacheEntry
}

func newCache(ttl time.Duration, max int) *cache {
	return &cache{ttl: ttl, max: max, entries: map[string]cacheEntry{}}
}

func (c *cache) get(k string) (*Info, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[k]
	if !ok || time.Now().After(e.expires) {
		return nil, false
	}
	return e.info, true
}

func (c *cache) set(k string, v *Info) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= c.max {
		c.entries = map[string]cacheEntry{} // грубо, но для домашней библиотеки достаточно
	}
	ttl := c.ttl
	if v == nil {
		ttl = 10 * time.Minute // «не найдено» помним недолго: книгу могут добавить в каталог, а мы — новый источник
	}
	c.entries[k] = cacheEntry{info: v, expires: time.Now().Add(ttl)}
}
