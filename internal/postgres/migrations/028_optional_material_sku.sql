ALTER TABLE materials
    ALTER COLUMN sku SET DEFAULT '',
    ALTER COLUMN sku DROP NOT NULL;

ALTER TABLE materials DROP CONSTRAINT IF EXISTS materials_sku_key;
DROP INDEX IF EXISTS materials_sku_key;

CREATE UNIQUE INDEX IF NOT EXISTS materials_sku_unique_idx
    ON materials (sku)
    WHERE sku <> '';
