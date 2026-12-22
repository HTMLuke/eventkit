ALTER TABLE workspace_settings
ADD COLUMN IF NOT EXISTS billing_language TEXT NOT NULL DEFAULT 'de';
