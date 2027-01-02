CREATE TABLE material_units (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    material_id UUID NOT NULL REFERENCES materials(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX material_units_material_id_idx
    ON material_units (material_id, created_at, id);

INSERT INTO material_units (material_id)
SELECT m.id
FROM materials m
CROSS JOIN LATERAL generate_series(1, m.total_quantity);

ALTER TABLE materials DROP COLUMN total_quantity;
