CREATE TABLE IF NOT EXISTS material_tags (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

ALTER TABLE materials
    ADD COLUMN IF NOT EXISTS tag_id UUID REFERENCES material_tags(id) ON DELETE SET NULL;

INSERT INTO material_tags (name)
SELECT DISTINCT btrim(category)
FROM materials
WHERE btrim(category) <> ''
ON CONFLICT (name) DO NOTHING;

UPDATE materials AS material
SET tag_id = tag.id
FROM material_tags AS tag
WHERE material.tag_id IS NULL
  AND btrim(material.category) = tag.name;

ALTER TABLE document_lines
    ADD COLUMN IF NOT EXISTS tag TEXT NOT NULL DEFAULT '';
