-- Места хранения в виде дерева: комната → шкаф → полка.
-- Уровни можно пропускать: шкаф без комнаты, полка прямо в шкафу.
CREATE TABLE locations (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    parent_id  uuid REFERENCES locations(id) ON DELETE RESTRICT,
    kind       text NOT NULL CHECK (kind IN ('room', 'cabinet', 'shelf')),
    name       text NOT NULL CHECK (length(trim(name)) > 0),
    sort_order integer NOT NULL DEFAULT 0,
    note       text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Внутри одного родителя имена не повторяются (без учёта регистра).
CREATE UNIQUE INDEX locations_unique_name
    ON locations (COALESCE(parent_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(name));

CREATE INDEX locations_parent_idx ON locations (parent_id);
