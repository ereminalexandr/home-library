-- Устройства, которые заходили в библиотеку.
-- Это и есть «белый список»: allowed = true — пускать, false — не пускать.
CREATE TABLE devices (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    token_hash   text        NOT NULL UNIQUE, -- sha256 от значения cookie; сам токен не храним
    name         text        NOT NULL,        -- «iPhone Маши», вводится при первом входе
    allowed      boolean     NOT NULL,
    user_agent   text        NOT NULL DEFAULT '',
    first_ip     text        NOT NULL DEFAULT '',
    last_ip      text        NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    note         text        NOT NULL DEFAULT ''  -- заметка администратора
);

CREATE INDEX devices_pending_idx ON devices (created_at) WHERE NOT allowed;
