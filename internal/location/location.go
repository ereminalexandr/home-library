// Package location — сервис мест хранения (комнаты, шкафы, полки).
package location

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/home/library/internal/platform"
)

//go:embed migrations/*.sql
var Migrations embed.FS

// Уровень вложенности: родитель должен быть «старше» ребёнка.
var kindRank = map[string]int{"room": 0, "cabinet": 1, "shelf": 2}

type Location struct {
	ID        string    `json:"id"`
	ParentID  *string   `json:"parent_id"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	SortOrder int       `json:"sort_order"`
	Note      string    `json:"note"`
	Path      string    `json:"path"`  // «Гостиная / Шкаф 1 / Полка 3»
	Depth     int       `json:"depth"` // 0 — верхний уровень
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Input struct {
	ParentID  *string `json:"parent_id"`
	Kind      string  `json:"kind"`
	Name      string  `json:"name"`
	SortOrder int     `json:"sort_order"`
	Note      string  `json:"note"`
}

// BookCounter спрашивает у catalog-service, сколько книг лежит в месте хранения.
// Нужен, чтобы не удалить полку, на которой есть книги.
type BookCounter interface {
	CountBooks(ctx context.Context, locationID string) (int, error)
}

type Service struct {
	db    *sql.DB
	books BookCounter // может быть nil — тогда проверка пропускается
}

func New(db *sql.DB, books BookCounter) *Service { return &Service{db: db, books: books} }

func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/locations", platform.Wrap(s.list))
	mux.HandleFunc("POST /api/locations", platform.Wrap(s.create))
	mux.HandleFunc("GET /api/locations/{id}", platform.Wrap(s.get))
	mux.HandleFunc("PUT /api/locations/{id}", platform.Wrap(s.update))
	mux.HandleFunc("DELETE /api/locations/{id}", platform.Wrap(s.delete))
}

// treeSQL строит дерево рекурсивным запросом и считает путь и порядок сортировки.
const treeSQL = `
WITH RECURSIVE t AS (
    SELECT id, parent_id, kind, name, sort_order, note, created_at, updated_at,
           name::text AS path, 0 AS depth,
           ARRAY[lpad(sort_order::text, 8, '0') || lower(name)] AS sort_key
    FROM locations WHERE parent_id IS NULL
  UNION ALL
    SELECT l.id, l.parent_id, l.kind, l.name, l.sort_order, l.note, l.created_at, l.updated_at,
           t.path || ' / ' || l.name, t.depth + 1,
           t.sort_key || (lpad(l.sort_order::text, 8, '0') || lower(l.name))
    FROM locations l JOIN t ON l.parent_id = t.id
)
SELECT id, parent_id, kind, name, sort_order, note, path, depth, created_at, updated_at FROM t`

func scanLocation(row interface{ Scan(...any) error }) (*Location, error) {
	l := &Location{}
	var parent sql.NullString
	err := row.Scan(&l.ID, &parent, &l.Kind, &l.Name, &l.SortOrder, &l.Note, &l.Path, &l.Depth, &l.CreatedAt, &l.UpdatedAt)
	if parent.Valid {
		l.ParentID = &parent.String
	}
	return l, err
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) error {
	rows, err := s.db.QueryContext(r.Context(), treeSQL+` ORDER BY sort_key`)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []*Location{}
	for rows.Next() {
		l, err := scanLocation(rows)
		if err != nil {
			return err
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	platform.WriteJSON(w, 200, out)
	return nil
}

func (s *Service) load(ctx context.Context, id string) (*Location, error) {
	if !platform.IsUUID(id) {
		return nil, platform.ErrNotFound
	}
	l, err := scanLocation(s.db.QueryRowContext(ctx, treeSQL+` WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platform.ErrNotFound
	}
	return l, err
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) error {
	l, err := s.load(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	platform.WriteJSON(w, 200, l)
	return nil
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) error {
	in, err := s.decodeAndValidate(r, "")
	if err != nil {
		return err
	}
	var id string
	err = s.db.QueryRowContext(r.Context(), `
		INSERT INTO locations (parent_id, kind, name, sort_order, note)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		in.ParentID, in.Kind, in.Name, in.SortOrder, in.Note).Scan(&id)
	if err != nil {
		return mapDBError(err)
	}
	l, err := s.load(r.Context(), id)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusCreated, l)
	return nil
}

func (s *Service) update(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if _, err := s.load(r.Context(), id); err != nil {
		return err
	}
	in, err := s.decodeAndValidate(r, id)
	if err != nil {
		return err
	}
	// Дети должны остаться «младше» по уровню, если поменяли kind.
	var minChildRank sql.NullInt64
	if err := s.db.QueryRowContext(r.Context(), `
		SELECT min(CASE kind WHEN 'room' THEN 0 WHEN 'cabinet' THEN 1 ELSE 2 END)
		FROM locations WHERE parent_id = $1`, id).Scan(&minChildRank); err != nil {
		return err
	}
	if minChildRank.Valid && int(minChildRank.Int64) <= kindRank[in.Kind] {
		return platform.NewError(409, "kind_conflict", "внутри есть места того же или более высокого уровня")
	}
	_, err = s.db.ExecContext(r.Context(), `
		UPDATE locations SET parent_id=$2, kind=$3, name=$4, sort_order=$5, note=$6, updated_at=now()
		WHERE id=$1`, id, in.ParentID, in.Kind, in.Name, in.SortOrder, in.Note)
	if err != nil {
		return mapDBError(err)
	}
	l, err := s.load(r.Context(), id)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, 200, l)
	return nil
}

func (s *Service) delete(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if _, err := s.load(r.Context(), id); err != nil {
		return err
	}
	var children int
	if err := s.db.QueryRowContext(r.Context(), `SELECT count(*) FROM locations WHERE parent_id=$1`, id).Scan(&children); err != nil {
		return err
	}
	if children > 0 {
		return platform.NewError(409, "has_children", "сначала удалите или перенесите вложенные места")
	}
	if s.books != nil {
		n, err := s.books.CountBooks(r.Context(), id)
		if err != nil {
			return platform.NewError(http.StatusBadGateway, "catalog_unavailable",
				"не удалось проверить, есть ли здесь книги: "+err.Error())
		}
		if n > 0 {
			return platform.NewError(409, "has_books", fmt.Sprintf("здесь лежит книг: %d — сначала переложите их", n))
		}
	}
	if _, err := s.db.ExecContext(r.Context(), `DELETE FROM locations WHERE id=$1`, id); err != nil {
		return mapDBError(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// decodeAndValidate проверяет ввод; selfID — id изменяемого места (пусто при создании).
func (s *Service) decodeAndValidate(r *http.Request, selfID string) (*Input, error) {
	var in Input
	if err := platform.DecodeJSON(r, &in); err != nil {
		return nil, err
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Note = strings.TrimSpace(in.Note)
	if in.Name == "" {
		return nil, platform.NewError(400, "name_required", "укажите название")
	}
	if utf8.RuneCountInString(in.Name) > 100 {
		return nil, platform.NewError(400, "name_too_long", "название длиннее 100 символов")
	}
	rank, ok := kindRank[in.Kind]
	if !ok {
		return nil, platform.NewError(400, "bad_kind", "kind должен быть room, cabinet или shelf")
	}
	if in.ParentID != nil && *in.ParentID == "" {
		in.ParentID = nil
	}
	if in.ParentID == nil {
		return &in, nil
	}

	parent, err := s.load(r.Context(), *in.ParentID)
	if errors.Is(err, platform.ErrNotFound) {
		return nil, platform.NewError(400, "parent_not_found", "родительское место не найдено")
	}
	if err != nil {
		return nil, err
	}
	if kindRank[parent.Kind] >= rank {
		return nil, platform.NewError(400, "bad_parent",
			fmt.Sprintf("%s не может лежать внутри %s", in.Kind, parent.Kind))
	}
	if selfID != "" {
		// Нельзя переместить место внутрь самого себя или своего потомка.
		var cycle bool
		err := s.db.QueryRowContext(r.Context(), `
			WITH RECURSIVE up AS (
				SELECT id, parent_id FROM locations WHERE id = $1
				UNION ALL
				SELECT l.id, l.parent_id FROM locations l JOIN up ON l.id = up.parent_id
			) SELECT EXISTS (SELECT 1 FROM up WHERE id = $2)`, *in.ParentID, selfID).Scan(&cycle)
		if err != nil {
			return nil, err
		}
		if cycle {
			return nil, platform.NewError(400, "cycle", "нельзя переместить место внутрь самого себя")
		}
	}
	return &in, nil
}

func mapDBError(err error) error {
	switch platform.PgCode(err) {
	case platform.PgUniqueViolation:
		return platform.NewError(409, "duplicate_name", "место с таким названием здесь уже есть")
	case platform.PgForeignKeyViolation:
		return platform.NewError(409, "in_use", "место используется")
	}
	return err
}

// ---------- клиент catalog-service ----------

// CatalogClient — HTTP-клиент к catalog-service внутри кластера.
// Адрес вида http://catalog:8080 — это DNS-имя Service в Kubernetes.
type CatalogClient struct {
	BaseURL string
	HTTP    *http.Client
}

func (c *CatalogClient) CountBooks(ctx context.Context, locationID string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.BaseURL+"/internal/books/count?location_id="+locationID, nil)
	if err != nil {
		return 0, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return 0, fmt.Errorf("catalog ответил %d", resp.StatusCode)
	}
	var body struct {
		Count int `json:"count"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return 0, err
	}
	return body.Count, nil
}
