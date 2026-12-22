// Package catalog — сервис книг и их выдачи.
package catalog

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lib/pq"

	"github.com/home/library/internal/isbn"
	"github.com/home/library/internal/platform"
)

//go:embed migrations/*.sql
var Migrations embed.FS

// LocationChecker проверяет, что место хранения существует (вызов location-service).
type LocationChecker interface {
	Exists(ctx context.Context, id string) (bool, error)
}

type Service struct {
	db        *sql.DB
	locations LocationChecker // nil — проверка отключена
	photos    PhotoStore      // nil — фотографии не проверяем и не удаляем
}

func New(db *sql.DB, locations LocationChecker, photos PhotoStore) *Service {
	return &Service{db: db, locations: locations, photos: photos}
}

func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/books", platform.Wrap(s.listBooks))
	mux.HandleFunc("POST /api/books", platform.Wrap(s.createBook))
	mux.HandleFunc("GET /api/books/{id}", platform.Wrap(s.getBook))
	mux.HandleFunc("PUT /api/books/{id}", platform.Wrap(s.updateBook))
	mux.HandleFunc("DELETE /api/books/{id}", platform.Wrap(s.deleteBook))

	mux.HandleFunc("GET /api/books/{id}/loans", platform.Wrap(s.bookLoans))
	mux.HandleFunc("POST /api/books/{id}/loans", platform.Wrap(s.lendBook))
	mux.HandleFunc("GET /api/loans", platform.Wrap(s.listLoans))
	mux.HandleFunc("POST /api/loans/{id}/return", platform.Wrap(s.returnLoan))
	mux.HandleFunc("GET /api/borrowers", platform.Wrap(s.borrowers))

	// Внутренний API — Ingress его наружу не публикует, вызывает только location-service.
	mux.HandleFunc("GET /internal/books/count", platform.Wrap(s.countByLocation))
}

// ---------- модели ----------

// BookInput — поля, которые пользователь заполняет в форме.
type BookInput struct {
	ISBN          string         `json:"isbn"`
	Title         string         `json:"title"`
	Subtitle      string         `json:"subtitle"`
	Authors       []string       `json:"authors"`
	Translators   []string       `json:"translators"`
	Publisher     string         `json:"publisher"`
	Year          *int           `json:"year"`
	Series        string         `json:"series"`
	SeriesNumber  string         `json:"series_number"`
	Language      string         `json:"language"`
	Pages         *int           `json:"pages"`
	Genres        []string       `json:"genres"`
	Tags          []string       `json:"tags"`
	Description   string         `json:"description"`
	CoverURL      string         `json:"cover_url"`
	Binding       string         `json:"binding"`
	LocationID    *string        `json:"location_id"`
	Condition     string         `json:"condition"`
	PurchaseDate  *platform.Date `json:"purchase_date"`
	PurchasePrice *float64       `json:"purchase_price"`
	Notes         string         `json:"notes"`
	// Свои фото: id файлов в media-service (сначала POST /api/media, потом id сюда).
	CoverPhotoID *string `json:"cover_photo_id"`
	SpinePhotoID *string `json:"spine_photo_id"`
}

type Book struct {
	ID string `json:"id"`
	BookInput
	Status     string    `json:"status"` // available | loaned
	ActiveLoan *Loan     `json:"active_loan"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	CreatedBy  string    `json:"created_by"`
	UpdatedBy  string    `json:"updated_by"`
}

type Loan struct {
	ID         string         `json:"id"`
	BookID     string         `json:"book_id"`
	BookTitle  string         `json:"book_title,omitempty"`
	Borrower   string         `json:"borrower"`
	LoanedAt   platform.Date  `json:"loaned_at"`
	DueAt      *platform.Date `json:"due_at"`
	ReturnedAt *platform.Date `json:"returned_at"`
	Overdue    bool           `json:"overdue"`
	Note       string         `json:"note"`
	CreatedBy  string         `json:"created_by"`
	ReturnedBy string         `json:"returned_by"`
}

// ---------- книги ----------

const bookColumns = `
	b.id, b.isbn, b.title, b.subtitle, b.authors, b.translators, b.publisher, b.year,
	b.series, b.series_number, b.language, b.pages, b.genres, b.tags, b.description,
	b.cover_url, b.binding, b.location_id, b.condition, b.purchase_date, b.purchase_price,
	b.notes, b.cover_photo_id, b.spine_photo_id, b.created_at, b.updated_at, b.created_by, b.updated_by,
	al.id, al.borrower, al.loaned_at, al.due_at, al.note, al.created_by`

const bookFrom = `
	FROM books b
	LEFT JOIN loans al ON al.book_id = b.id AND al.returned_at IS NULL`

func scanBook(row interface{ Scan(...any) error }, extra ...any) (*Book, error) {
	b := &Book{}
	var (
		year, pages                        sql.NullInt64
		locationID                         sql.NullString
		purchaseDate                       *platform.Date
		price                              sql.NullFloat64
		loanID, borrower, loanNote, loanBy sql.NullString
		loanedAt, dueAt                    *platform.Date
	)
	dest := []any{
		&b.ID, &b.ISBN, &b.Title, &b.Subtitle, pq.Array(&b.Authors), pq.Array(&b.Translators),
		&b.Publisher, &year, &b.Series, &b.SeriesNumber, &b.Language, &pages,
		pq.Array(&b.Genres), pq.Array(&b.Tags), &b.Description, &b.CoverURL, &b.Binding,
		&locationID, &b.Condition, &purchaseDate, &price, &b.Notes,
		&b.CoverPhotoID, &b.SpinePhotoID,
		&b.CreatedAt, &b.UpdatedAt, &b.CreatedBy, &b.UpdatedBy,
		&loanID, &borrower, &loanedAt, &dueAt, &loanNote, &loanBy,
	}
	if err := row.Scan(append(dest, extra...)...); err != nil {
		return nil, err
	}
	b.Year = nullInt(year)
	b.Pages = nullInt(pages)
	if locationID.Valid {
		b.LocationID = &locationID.String
	}
	b.PurchaseDate = purchaseDate
	if price.Valid {
		b.PurchasePrice = &price.Float64
	}
	b.Status = "available"
	if loanID.Valid {
		b.Status = "loaned"
		b.ActiveLoan = &Loan{
			ID: loanID.String, BookID: b.ID, Borrower: borrower.String,
			DueAt: dueAt, Note: loanNote.String, CreatedBy: loanBy.String,
		}
		if loanedAt != nil {
			b.ActiveLoan.LoanedAt = *loanedAt
		}
		b.ActiveLoan.Overdue = isOverdue(dueAt, nil)
	}
	for _, p := range []*[]string{&b.Authors, &b.Translators, &b.Genres, &b.Tags} {
		if *p == nil {
			*p = []string{}
		}
	}
	return b, nil
}

func nullInt(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)
	return &v
}

func isOverdue(due, returned *platform.Date) bool {
	return returned == nil && due != nil && due.Before(platform.Today().Time)
}

type bookList struct {
	Items []*Book `json:"items"`
	Total int     `json:"total"`
}

// listBooks: GET /api/books?q=толстой&location_id=…&location_id=…&status=loaned&isbn=…&sort=title&limit=50&offset=0
func (s *Service) listBooks(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	var (
		where []string
		args  []any
	)
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}

	// Каждое слово запроса должно встретиться в книге (И).
	for _, word := range strings.Fields(strings.ToLower(q.Get("q"))) {
		where = append(where, "b.search LIKE "+arg("%"+escapeLike(word)+"%"))
	}
	if ids := q["location_id"]; len(ids) > 0 {
		for _, id := range ids {
			if !platform.IsUUID(id) {
				return platform.NewError(400, "bad_location_id", "неверный location_id")
			}
		}
		where = append(where, "b.location_id = ANY("+arg(pq.Array(ids))+"::uuid[])")
	}
	if q.Get("no_location") == "true" {
		where = append(where, "b.location_id IS NULL")
	}
	switch q.Get("status") {
	case "":
	case "available":
		where = append(where, "al.id IS NULL")
	case "loaned":
		where = append(where, "al.id IS NOT NULL")
	default:
		return platform.NewError(400, "bad_status", "status: available или loaned")
	}
	if raw := q.Get("isbn"); raw != "" {
		n, err := isbn.Normalize(raw)
		if err != nil {
			return platform.NewError(400, "invalid_isbn", "неверный ISBN")
		}
		where = append(where, "b.isbn = "+arg(n))
	}

	order := "lower(b.title), b.id"
	switch q.Get("sort") {
	case "", "title":
	case "author":
		order = "lower(coalesce(b.authors[1], '')), lower(b.title), b.id"
	case "created":
		order = "b.created_at DESC, b.id"
	case "year":
		order = "b.year DESC NULLS LAST, lower(b.title), b.id"
	default:
		return platform.NewError(400, "bad_sort", "sort: title, author, created или year")
	}

	limit := clampInt(q.Get("limit"), 50, 1, 200)
	offset := clampInt(q.Get("offset"), 0, 0, 1_000_000)

	query := "SELECT " + bookColumns + ", count(*) OVER () " + bookFrom
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY " + order + " LIMIT " + arg(limit) + " OFFSET " + arg(offset)

	rows, err := s.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	res := bookList{Items: []*Book{}}
	for rows.Next() {
		var total int
		b, err := scanBook(rows, &total)
		if err != nil {
			return err
		}
		res.Total = total
		res.Items = append(res.Items, b)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(res.Items) == 0 && offset > 0 {
		// страница за пределами списка — всё равно сообщим общее количество
		query := "SELECT count(*) " + bookFrom
		if len(where) > 0 {
			query += " WHERE " + strings.Join(where, " AND ")
		}
		if err := s.db.QueryRowContext(r.Context(), query, args[:len(args)-2]...).Scan(&res.Total); err != nil {
			return err
		}
	}
	platform.WriteJSON(w, 200, res)
	return nil
}

func (s *Service) loadBook(ctx context.Context, id string) (*Book, error) {
	if !platform.IsUUID(id) {
		return nil, platform.ErrNotFound
	}
	b, err := scanBook(s.db.QueryRowContext(ctx, "SELECT "+bookColumns+bookFrom+" WHERE b.id = $1", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platform.ErrNotFound
	}
	return b, err
}

func (s *Service) getBook(w http.ResponseWriter, r *http.Request) error {
	b, err := s.loadBook(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	platform.WriteJSON(w, 200, b)
	return nil
}

func (s *Service) createBook(w http.ResponseWriter, r *http.Request) error {
	in, err := s.decodeBook(r)
	if err != nil {
		return err
	}
	if err := s.checkPhotos(r.Context(), in, nil); err != nil {
		return err
	}
	who := platform.DeviceName(r)
	var id string
	err = s.db.QueryRowContext(r.Context(), `
		INSERT INTO books (isbn, title, subtitle, authors, translators, publisher, year, series,
			series_number, language, pages, genres, tags, description, cover_url, binding,
			location_id, condition, purchase_date, purchase_price, notes, cover_photo_id, spine_photo_id,
			search, created_by, updated_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$25)
		RETURNING id`, bookArgs(in, who)...).Scan(&id)
	if err != nil {
		return mapDBError(err)
	}
	b, err := s.loadBook(r.Context(), id)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusCreated, b)
	return nil
}

func (s *Service) updateBook(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	old, err := s.loadBook(r.Context(), id)
	if err != nil {
		return err
	}
	in, err := s.decodeBook(r)
	if err != nil {
		return err
	}
	if err := s.checkPhotos(r.Context(), in, old); err != nil {
		return err
	}
	args := append(bookArgs(in, platform.DeviceName(r)), id)
	_, err = s.db.ExecContext(r.Context(), `
		UPDATE books SET isbn=$1, title=$2, subtitle=$3, authors=$4, translators=$5, publisher=$6,
			year=$7, series=$8, series_number=$9, language=$10, pages=$11, genres=$12, tags=$13,
			description=$14, cover_url=$15, binding=$16, location_id=$17, condition=$18,
			purchase_date=$19, purchase_price=$20, notes=$21,
			cover_photo_id=$22, spine_photo_id=$23, search=$24, updated_by=$25, updated_at=now()
		WHERE id=$26`, args...)
	if err != nil {
		return mapDBError(err)
	}
	s.dropPhotos(r.Context(), old.photoIDs()) // оставшиеся у книги фото не тронет
	b, err := s.loadBook(r.Context(), id)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, 200, b)
	return nil
}

func (s *Service) deleteBook(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	old, err := s.loadBook(r.Context(), id)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(r.Context(), `DELETE FROM books WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return platform.ErrNotFound
	}
	s.dropPhotos(r.Context(), old.photoIDs())
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func bookArgs(in *BookInput, who string) []any {
	var purchaseDate any
	if in.PurchaseDate != nil {
		purchaseDate = *in.PurchaseDate
	}
	return []any{
		in.ISBN, in.Title, in.Subtitle, pq.Array(in.Authors), pq.Array(in.Translators),
		in.Publisher, in.Year, in.Series, in.SeriesNumber, in.Language, in.Pages,
		pq.Array(in.Genres), pq.Array(in.Tags), in.Description, in.CoverURL, in.Binding,
		in.LocationID, in.Condition, purchaseDate, in.PurchasePrice, in.Notes,
		in.CoverPhotoID, in.SpinePhotoID,
		searchText(in), who,
	}
}

// searchText склеивает поля, по которым ищем, в одну строку в нижнем регистре.
func searchText(in *BookInput) string {
	parts := []string{in.Title, in.Subtitle, in.Publisher, in.Series, in.ISBN}
	parts = append(parts, in.Authors...)
	parts = append(parts, in.Translators...)
	parts = append(parts, in.Genres...)
	parts = append(parts, in.Tags...)
	if isbn10, ok := isbn.To10(in.ISBN); ok {
		parts = append(parts, isbn10)
	}
	return strings.ToLower(strings.Join(parts, " "))
}

func (s *Service) decodeBook(r *http.Request) (*BookInput, error) {
	var in BookInput
	if err := platform.DecodeJSON(r, &in); err != nil {
		return nil, err
	}
	bad := func(code, msg string) error { return platform.NewError(400, code, msg) }

	trim := func(ps ...*string) {
		for _, p := range ps {
			*p = strings.TrimSpace(*p)
		}
	}
	trim(&in.ISBN, &in.Title, &in.Subtitle, &in.Publisher, &in.Series, &in.SeriesNumber,
		&in.Language, &in.Description, &in.CoverURL, &in.Binding, &in.Condition, &in.Notes)
	in.Language = strings.ToLower(in.Language)

	if in.Title == "" {
		return nil, bad("title_required", "укажите название")
	}
	if utf8.RuneCountInString(in.Title) > 500 {
		return nil, bad("title_too_long", "название длиннее 500 символов")
	}
	if in.ISBN != "" {
		n, err := isbn.Normalize(in.ISBN)
		if err != nil {
			return nil, bad("invalid_isbn", "неверный ISBN: проверьте цифры")
		}
		in.ISBN = n
	}
	for _, list := range []*[]string{&in.Authors, &in.Translators, &in.Genres, &in.Tags} {
		*list = cleanList(*list)
		if len(*list) > 50 {
			return nil, bad("too_many_items", "слишком длинный список (больше 50)")
		}
	}
	if in.Year != nil && (*in.Year < 1400 || *in.Year > 2100) {
		return nil, bad("bad_year", "год должен быть от 1400 до 2100")
	}
	if in.Pages != nil && *in.Pages <= 0 {
		return nil, bad("bad_pages", "число страниц должно быть положительным")
	}
	if in.PurchasePrice != nil && *in.PurchasePrice < 0 {
		return nil, bad("bad_price", "цена не может быть отрицательной")
	}
	if in.CoverURL != "" && !strings.HasPrefix(in.CoverURL, "https://") && !strings.HasPrefix(in.CoverURL, "http://") {
		return nil, bad("bad_cover_url", "ссылка на обложку должна начинаться с http(s)://")
	}
	if in.LocationID != nil && *in.LocationID == "" {
		in.LocationID = nil
	}
	if in.LocationID != nil {
		if !platform.IsUUID(*in.LocationID) {
			return nil, bad("bad_location_id", "неверный location_id")
		}
		if s.locations != nil {
			ok, err := s.locations.Exists(r.Context(), *in.LocationID)
			if err != nil {
				return nil, platform.NewError(http.StatusBadGateway, "location_unavailable",
					"сервис мест хранения недоступен: "+err.Error())
			}
			if !ok {
				return nil, bad("location_not_found", "место хранения не найдено")
			}
		}
	}
	return &in, nil
}

// cleanList убирает пробелы, пустые строки и повторы, сохраняя порядок.
func cleanList(in []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, v := range in {
		v = strings.TrimSpace(v)
		key := strings.ToLower(v)
		if v == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, v)
	}
	return out
}

func (s *Service) countByLocation(w http.ResponseWriter, r *http.Request) error {
	id := r.URL.Query().Get("location_id")
	if !platform.IsUUID(id) {
		return platform.NewError(400, "bad_location_id", "неверный location_id")
	}
	var n int
	if err := s.db.QueryRowContext(r.Context(), `SELECT count(*) FROM books WHERE location_id=$1`, id).Scan(&n); err != nil {
		return err
	}
	platform.WriteJSON(w, 200, map[string]int{"count": n})
	return nil
}

// ---------- выдача ----------

const loanColumns = `l.id, l.book_id, b.title, l.borrower, l.loaned_at, l.due_at, l.returned_at,
	l.note, l.created_by, l.returned_by`

func scanLoan(row interface{ Scan(...any) error }) (*Loan, error) {
	l := &Loan{}
	err := row.Scan(&l.ID, &l.BookID, &l.BookTitle, &l.Borrower, &l.LoanedAt, &l.DueAt,
		&l.ReturnedAt, &l.Note, &l.CreatedBy, &l.ReturnedBy)
	if err != nil {
		return nil, err
	}
	l.Overdue = isOverdue(l.DueAt, l.ReturnedAt)
	return l, nil
}

func (s *Service) queryLoans(ctx context.Context, where string, args ...any) ([]*Loan, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+loanColumns+`
		FROM loans l JOIN books b ON b.id = l.book_id `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Loan{}
	for rows.Next() {
		l, err := scanLoan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// bookLoans — история выдачи одной книги, новые сверху.
func (s *Service) bookLoans(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if _, err := s.loadBook(r.Context(), id); err != nil {
		return err
	}
	loans, err := s.queryLoans(r.Context(), `WHERE l.book_id=$1 ORDER BY l.loaned_at DESC, l.created_at DESC`, id)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, 200, loans)
	return nil
}

// listLoans: GET /api/loans?active=true&borrower=Петя
func (s *Service) listLoans(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	var conds []string
	var args []any
	if q.Get("active") == "true" {
		conds = append(conds, "l.returned_at IS NULL")
	}
	if b := strings.TrimSpace(q.Get("borrower")); b != "" {
		args = append(args, b)
		conds = append(conds, fmt.Sprintf("lower(l.borrower) = lower($%d)", len(args)))
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}
	loans, err := s.queryLoans(r.Context(), where+` ORDER BY l.returned_at IS NULL DESC, l.loaned_at DESC LIMIT 500`, args...)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, 200, loans)
	return nil
}

type lendInput struct {
	Borrower string         `json:"borrower"`
	LoanedAt *platform.Date `json:"loaned_at"`
	DueAt    *platform.Date `json:"due_at"`
	Note     string         `json:"note"`
}

func (s *Service) lendBook(w http.ResponseWriter, r *http.Request) error {
	bookID := r.PathValue("id")
	if _, err := s.loadBook(r.Context(), bookID); err != nil {
		return err
	}
	var in lendInput
	if err := platform.DecodeJSON(r, &in); err != nil {
		return err
	}
	in.Borrower = strings.TrimSpace(in.Borrower)
	if in.Borrower == "" {
		return platform.NewError(400, "borrower_required", "укажите, кому выдаёте книгу")
	}
	loanedAt := platform.Today()
	if in.LoanedAt != nil {
		loanedAt = *in.LoanedAt
	}
	var due any
	if in.DueAt != nil {
		if in.DueAt.Before(loanedAt.Time) {
			return platform.NewError(400, "bad_due", "срок возврата раньше даты выдачи")
		}
		due = *in.DueAt
	}
	var id string
	err := s.db.QueryRowContext(r.Context(), `
		INSERT INTO loans (book_id, borrower, loaned_at, due_at, note, created_by)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		bookID, in.Borrower, loanedAt, due, strings.TrimSpace(in.Note), platform.DeviceName(r)).Scan(&id)
	if platform.PgCode(err) == platform.PgUniqueViolation {
		return platform.NewError(409, "already_loaned", "книга уже выдана — сначала отметьте возврат")
	}
	if err != nil {
		return err
	}
	loans, err := s.queryLoans(r.Context(), `WHERE l.id=$1`, id)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusCreated, loans[0])
	return nil
}

type returnInput struct {
	ReturnedAt *platform.Date `json:"returned_at"`
}

func (s *Service) returnLoan(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if !platform.IsUUID(id) {
		return platform.ErrNotFound
	}
	var in returnInput
	if r.ContentLength != 0 {
		if err := platform.DecodeJSON(r, &in); err != nil {
			return err
		}
	}
	returned := platform.Today()
	if in.ReturnedAt != nil {
		returned = *in.ReturnedAt
	}
	res, err := s.db.ExecContext(r.Context(), `
		UPDATE loans SET returned_at=$2, returned_by=$3
		WHERE id=$1 AND returned_at IS NULL`, id, returned, platform.DeviceName(r))
	if platform.PgCode(err) == platform.PgCheckViolation {
		return platform.NewError(400, "bad_return_date", "дата возврата раньше даты выдачи")
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return platform.NewError(404, "not_found", "активная выдача не найдена (уже возвращена?)")
	}
	loans, err := s.queryLoans(r.Context(), `WHERE l.id=$1`, id)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, 200, loans[0])
	return nil
}

// borrowers — список тех, кому раньше выдавали книги (для подсказки в форме).
func (s *Service) borrowers(w http.ResponseWriter, r *http.Request) error {
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT borrower FROM loans GROUP BY borrower ORDER BY max(loaned_at) DESC LIMIT 200`)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var b string
		if err := rows.Scan(&b); err != nil {
			return err
		}
		out = append(out, b)
	}
	platform.WriteJSON(w, 200, out)
	return rows.Err()
}

// ---------- вспомогательное ----------

func mapDBError(err error) error {
	switch platform.PgCode(err) {
	case platform.PgCheckViolation:
		return platform.NewError(400, "check_failed", "значение не прошло проверку базы данных")
	}
	return err
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func clampInt(raw string, def, min, max int) int {
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	if n < min {
		return min
	}
	if n > max {
		return max
	}
	return n
}

// ---------- клиент location-service ----------

type LocationClient struct {
	BaseURL string // http://location:8080
	HTTP    *http.Client
}

func (c *LocationClient) Exists(ctx context.Context, id string) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/locations/"+id, nil)
	if err != nil {
		return false, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	}
	return false, fmt.Errorf("location ответил %d", resp.StatusCode)
}
