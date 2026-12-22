-- pg_trgm даёт быстрый поиск по подстроке (ILIKE '%толст%').
-- Начиная с PostgreSQL 13 расширение «доверенное»: его может создать владелец базы.
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE books (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    isbn           text    NOT NULL DEFAULT '',   -- ISBN-13 без дефисов; у старых книг может не быть
    title          text    NOT NULL CHECK (length(trim(title)) > 0),
    subtitle       text    NOT NULL DEFAULT '',
    authors        text[]  NOT NULL DEFAULT '{}',
    translators    text[]  NOT NULL DEFAULT '{}',
    publisher      text    NOT NULL DEFAULT '',
    year           integer CHECK (year BETWEEN 1400 AND 2100),
    series         text    NOT NULL DEFAULT '',
    series_number  text    NOT NULL DEFAULT '',   -- текстом: бывает «3», «3а», «II»
    language       text    NOT NULL DEFAULT '',   -- код языка: ru, en …
    pages          integer CHECK (pages > 0),
    genres         text[]  NOT NULL DEFAULT '{}',
    tags           text[]  NOT NULL DEFAULT '{}',
    description    text    NOT NULL DEFAULT '',   -- аннотация
    cover_url      text    NOT NULL DEFAULT '',
    binding        text    NOT NULL DEFAULT '',   -- формат / переплёт
    location_id    uuid,                          -- id из location-service (другая база, поэтому без FK)
    condition      text    NOT NULL DEFAULT '',
    purchase_date  date,
    purchase_price numeric(10, 2) CHECK (purchase_price >= 0),
    notes          text    NOT NULL DEFAULT '',
    search         text    NOT NULL DEFAULT '',   -- склейка полей в нижнем регистре для поиска
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    created_by     text    NOT NULL DEFAULT '',   -- имя устройства
    updated_by     text    NOT NULL DEFAULT ''
);

CREATE INDEX books_search_trgm ON books USING gin (search gin_trgm_ops);
CREATE INDEX books_isbn_idx     ON books (isbn) WHERE isbn <> '';
CREATE INDEX books_location_idx ON books (location_id);

-- Выдача книг. Запись не удаляется при возврате — так сохраняется история.
CREATE TABLE loans (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    book_id     uuid NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    borrower    text NOT NULL CHECK (length(trim(borrower)) > 0),  -- кому выдана
    loaned_at   date NOT NULL DEFAULT current_date,
    due_at      date,                                              -- вернуть до (необязательно)
    returned_at date,                                              -- NULL — ещё не вернули
    note        text NOT NULL DEFAULT '',
    created_by  text NOT NULL DEFAULT '',
    returned_by text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (returned_at IS NULL OR returned_at >= loaned_at),
    CHECK (due_at IS NULL OR due_at >= loaned_at)
);

-- Одновременно у книги может быть только одна активная выдача.
CREATE UNIQUE INDEX loans_one_active ON loans (book_id) WHERE returned_at IS NULL;
CREATE INDEX loans_book_idx ON loans (book_id, loaned_at DESC);
