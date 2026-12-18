CREATE TABLE IF NOT EXISTS sets (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS set_items (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  set_id UUID NOT NULL REFERENCES sets(id) ON DELETE CASCADE,
  item_type TEXT NOT NULL CHECK (item_type IN ('case', 'material')),
  case_id UUID REFERENCES cases(id) ON DELETE CASCADE,
  material_id UUID REFERENCES materials(id) ON DELETE CASCADE,
  quantity INTEGER NOT NULL DEFAULT 1 CHECK (quantity > 0),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CHECK (
    (item_type = 'case' AND case_id IS NOT NULL AND material_id IS NULL) OR
    (item_type = 'material' AND material_id IS NOT NULL AND case_id IS NULL)
  )
);

CREATE UNIQUE INDEX IF NOT EXISTS set_items_unique_case
  ON set_items (set_id, case_id)
  WHERE item_type = 'case';

CREATE UNIQUE INDEX IF NOT EXISTS set_items_unique_material
  ON set_items (set_id, material_id)
  WHERE item_type = 'material';