ALTER TABLE workspace_settings
ADD COLUMN IF NOT EXISTS billing_date_format TEXT NOT NULL DEFAULT 'dd/mm/yyyy';
